#!/usr/bin/env python3
"""Host-side GanglAPI image updater. The web app can only request a trusted release."""
import argparse
import copy
import datetime as dt
import fcntl
import json
import logging
import os
from pathlib import Path
import re
import shutil
import subprocess
import threading
import time
import urllib.error
import urllib.request


def utcnow():
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds")


def atomic_json(path, data, mode=0o600):
    path = Path(path)
    temporary = path.with_name(path.name + ".tmp")
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, mode)
    os.fchmod(fd, mode)
    with os.fdopen(fd, "w") as stream:
        json.dump(data, stream, ensure_ascii=False, indent=2)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


def read_json(path):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd) as stream:
        if os.fstat(stream.fileno()).st_size > 2 * 1024 * 1024:
            raise ValueError("JSON file is too large")
        return json.load(stream)


def validate_manifest(data, repository, image_repository):
    if data.get("schema") != 1 or data.get("application") != "ganglapi":
        raise ValueError("Unsupported release manifest")
    if data.get("repository", "").lower() != repository.lower():
        raise ValueError("Release belongs to another repository")
    if data.get("image_repository") != image_repository:
        raise ValueError("Release image is outside the configured repository")
    if not re.fullmatch(r"sha256:[a-f0-9]{64}", data.get("image_digest", "")):
        raise ValueError("Release must pin an image digest")
    if not re.fullmatch(r"[a-f0-9]{40}", data.get("commit", "")):
        raise ValueError("Invalid release commit")
    if not re.fullmatch(r"\d+\.\d+\.\d+", data.get("version", "")):
        raise ValueError("Invalid release version")
    if type(data.get("sequence")) is not int or data["sequence"] < 1:
        raise ValueError("Invalid release sequence")
    return data


class GitHub:
    def __init__(self, repository, token=""):
        if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
            raise ValueError("Invalid repository")
        self.repository = repository
        self.token = token

    def get(self, url, asset=False):
        if not url.startswith("https://api.github.com/"):
            raise ValueError("Only the GitHub API is allowed")
        headers = {"User-Agent": "GanglAPI-Updater", "Accept": "application/octet-stream" if asset else "application/vnd.github+json"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token

        class Redirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, req, fp, code, msg, response_headers, newurl):
                if not newurl.startswith("https://"):
                    raise ValueError("Insecure release redirect")
                request = super().redirect_request(req, fp, code, msg, response_headers, newurl)
                if not newurl.startswith("https://api.github.com/"):
                    request.remove_header("Authorization")
                return request

        opener = urllib.request.build_opener(Redirect())
        with opener.open(urllib.request.Request(url, headers=headers), timeout=30) as response:
            body = response.read(2 * 1024 * 1024 + 1)
            if len(body) > 2 * 1024 * 1024:
                raise ValueError("Release response is too large")
            return json.loads(body)

    def latest(self, image_repository):
        def resolve(release):
            if release.get("draft") or release.get("prerelease") or not release.get("tag_name", "").startswith("gangl-v"):
                return None
            assets = [asset for asset in release.get("assets", []) if asset["name"] == "gangl-update.json"]
            if len(assets) != 1:
                return None
            data = validate_manifest(self.get(assets[0]["url"], asset=True), self.repository, image_repository)
            data["release_url"] = release["html_url"]
            return data

        # GitHub's designated latest release can be visible before the paginated
        # listing catches up. Prefer that endpoint so new releases are detected.
        try:
            release = self.get(f"https://api.github.com/repos/{self.repository}/releases/latest")
        except urllib.error.HTTPError as error:
            if error.code != 404:
                raise
        else:
            result = resolve(release)
            if result:
                return result
        releases = self.get(f"https://api.github.com/repos/{self.repository}/releases?per_page=30")
        for release in releases:
            result = resolve(release)
            if result:
                return result
        return None


class Updater:
    def __init__(self, config, runner=None):
        self.config = config
        self.run_command = runner or subprocess.run
        self.bridge = Path(config["bridge"])
        self.state_dir = Path(config["state_dir"])
        self.override = self.state_dir / "compose-updater.json"
        self.state_path = self.state_dir / "state.json"
        self.lock = threading.RLock()
        self.release = None
        self.worker = None
        self.status = {
            "state": "idle", "phase": "idle", "message": "",
            "current_version": "", "latest_version": "", "has_update": False,
            "release_url": "", "updated_at": utcnow(),
        }
        self.github = GitHub(config["repository"], os.environ.get("GANGL_GITHUB_TOKEN", ""))
        self.state = read_json(self.state_path) if self.state_path.exists() else {}

    def command(self, args, timeout=120, stdout=None):
        result = self.run_command(args, cwd=self.config["working_dir"], stdin=subprocess.DEVNULL,
                                  stdout=stdout or subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
        if result.returncode:
            # No environment values or raw Docker errors are sent to the web UI.
            raise RuntimeError(f"{args[0]} {args[1]} failed (exit {result.returncode})")
        return result.stdout

    def compose(self):
        args = ["docker", "compose", "-p", self.config["project"]]
        for file in self.config["compose_files"]:
            args += ["-f", file]
        return args + ["-f", str(self.override)]

    def container(self):
        result = self.command(self.compose() + ["ps", "-a", "-q", self.config["service"]]).decode().strip().splitlines()
        if len(result) != 1:
            raise RuntimeError("Expected one application container")
        return json.loads(self.command(["docker", "inspect", result[0]]))[0]

    def publish(self, **fields):
        with self.lock:
            self.status.update(fields)
            self.status["updated_at"] = utcnow()
            atomic_json(self.bridge / "status.json", self.status, 0o644)

    def check(self):
        release = self.github.latest(self.config["image_repository"])
        current = self.container()
        labels = current["Config"].get("Labels") or {}
        running_commit = labels.get("org.opencontainers.image.revision", "")
        version = labels.get("org.opencontainers.image.version", self.config.get("initial_version", ""))
        self.release = release
        sequence = self.state.get("sequence", 0)
        has_update = bool(release and release["commit"] != running_commit and release["sequence"] > sequence)
        self.publish(current_version=version, latest_version=release["version"] if release else version,
                     has_update=has_update, release_url=release.get("release_url", "") if release else "")
        if self.status["state"] == "failed" and self.status["phase"] == "checking":
            self.publish(state="idle", phase="idle", message="")

    def take_request(self):
        request = self.bridge / "request.json"
        try:
            data = read_json(request)
        except FileNotFoundError:
            return None
        except (OSError, ValueError):
            request.unlink(missing_ok=True)
            return None
        request.unlink(missing_ok=True)
        if not isinstance(data, dict) or set(data) != {"id"} or not isinstance(data["id"], str) or not re.fullmatch(r"[a-zA-Z0-9-]{1,80}", data["id"]):
            return None
        return data["id"]

    def backup(self, operation):
        destination = self.state_dir / "backups" / operation
        destination.mkdir(parents=True, mode=0o700)
        with (destination / "database.dump").open("xb") as out:
            self.command(["docker", "exec", self.config["postgres_container"], "sh", "-c",
                          'exec pg_dump -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-sub2api}" -Fc'],
                         timeout=600, stdout=out)
            out.flush()
            os.fsync(out.fileno())
        if (destination / "database.dump").stat().st_size < 32:
            raise RuntimeError("Database backup is empty")
        shutil.copy2(self.override, destination / "compose-updater.json")
        for index, file in enumerate(self.config["compose_files"]):
            shutil.copy2(file, destination / f"compose-{index}.yaml")
        env = Path(self.config["working_dir"]) / ".env"
        if env.exists():
            shutil.copy2(env, destination / "environment.env")
        # Only mount sources are archived. The application is stopped first.
        mounts = self.container().get("Mounts", [])
        for index, mount in enumerate(mounts):
            target = mount.get("Destination", "")
            if target == self.config.get("app_data", "/app/data"):
                source = Path(mount["Source"])
                with (destination / f"app-data-{index}.tar").open("xb") as out:
                    self.command(["tar", "-C", str(source), "-cf", "-", "."], timeout=600, stdout=out)
        return destination

    def wait_healthy(self, image, timeout=180):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            try:
                container = self.container()
                state = container["State"]
                if container["Image"] == image and state.get("Health", {}).get("Status") == "healthy":
                    return
            except Exception:
                pass
            time.sleep(3)
        raise RuntimeError("The application did not become healthy")

    def recreate(self):
        self.command(self.compose() + ["up", "-d", "--no-deps", "--no-build", "--pull", "never", self.config["service"]], timeout=180)

    def update(self, operation):
        old_override = None
        old_image = None
        backup = None
        try:
            self.publish(state="running", phase="checking", message="正在检查 GanglAPI 发布版本", operation_id=operation)
            self.check()
            if not self.status["has_update"]:
                self.publish(state="succeeded", phase="complete", message="当前已是最新发布版本")
                return
            target = copy.deepcopy(self.release)
            ref = target["image_repository"] + "@" + target["image_digest"]
            self.publish(phase="pulling", message="正在下载 GanglAPI 镜像")
            self.command(["docker", "pull", ref], timeout=900)
            image = json.loads(self.command(["docker", "image", "inspect", ref]))[0]
            labels = image.get("Config", {}).get("Labels") or {}
            if labels.get("org.opencontainers.image.revision") != target["commit"] or labels.get("org.opencontainers.image.source") != "https://github.com/" + self.config["repository"]:
                raise RuntimeError("Image provenance does not match the release")
            current = self.container()
            old_image = current["Image"]
            old_override = read_json(self.override)
            journal = {"operation": operation, "old_override": old_override, "old_image": old_image,
                       "target": target, "phase": "stopping"}
            atomic_json(self.state_dir / "pending.json", journal)
            self.publish(phase="backing_up", message="正在备份数据库和站点文件")
            self.command(self.compose() + ["stop", "-t", "45", self.config["service"]], timeout=70)
            backup = self.backup(operation)
            journal.update(phase="backed_up", backup=str(backup))
            atomic_json(self.state_dir / "pending.json", journal)
            next_override = copy.deepcopy(old_override)
            next_override["services"][self.config["service"]]["image"] = ref
            atomic_json(self.override, next_override)
            journal["phase"] = "switching"
            atomic_json(self.state_dir / "pending.json", journal)
            self.publish(phase="deploying", message="正在切换应用容器")
            self.recreate()
            self.publish(phase="health_check", message="正在确认新版本可用")
            self.wait_healthy(image["Id"])
            self.state = {"sequence": target["sequence"], "commit": target["commit"], "version": target["version"],
                          "image": ref, "backup": str(backup), "previous_image": old_image}
            atomic_json(self.state_path, self.state)
            (self.state_dir / "pending.json").unlink()
            self.publish(state="succeeded", phase="complete", message="更新完成",
                         current_version=target["version"], has_update=False)
        except Exception:
            logging.exception("Update operation %s failed", operation)
            if old_override:
                self.publish(phase="recovering", message="更新未完成，正在恢复原应用镜像")
                try:
                    # Existing migration files are immutable; do not automatically
                    # restore databases after schema changes or accepted writes.
                    old_override["services"][self.config["service"]]["image"] = old_image
                    atomic_json(self.override, old_override)
                    self.recreate()
                    self.wait_healthy(old_image)
                    (self.state_dir / "pending.json").unlink(missing_ok=True)
                    message = "更新失败，已恢复原应用镜像，数据库备份已保留"
                except Exception:
                    logging.exception("Image recovery failed")
                    message = "更新和镜像恢复均未完成，请联系管理员检查 VPS；备份已保留"
            else:
                message = "更新未完成，请检查 VPS 更新服务日志后重试"
            self.publish(state="failed", phase="failed", message=message)

    def recover_interrupted(self):
        pending = self.state_dir / "pending.json"
        if not pending.exists():
            return
        journal = read_json(pending)
        target = journal["target"]
        try:
            container = self.container()
            labels = container["Config"].get("Labels") or {}
            if labels.get("org.opencontainers.image.revision") == target["commit"] and container["State"].get("Health", {}).get("Status") == "healthy":
                self.state = {"sequence": target["sequence"], "commit": target["commit"], "version": target["version"]}
                atomic_json(self.state_path, self.state)
                pending.unlink()
                self.publish(state="succeeded", phase="complete", message="更新完成")
                return
            override = journal["old_override"]
            override["services"][self.config["service"]]["image"] = journal["old_image"]
            atomic_json(self.override, override)
            self.recreate()
            self.wait_healthy(journal["old_image"])
            pending.unlink()
            self.publish(state="failed", phase="failed", message="上次更新被中断，已恢复原应用镜像")
        except Exception:
            logging.exception("Interrupted update recovery failed")
            self.publish(state="failed", phase="failed", message="上次更新被中断，请检查 VPS 更新服务；备份已保留")

    def serve(self):
        self.recover_interrupted()
        next_check = 0
        while True:
            active = self.worker and self.worker.is_alive()
            if not active and not (self.state_dir / "pending.json").exists():
                operation = self.take_request()
                if operation:
                    self.worker = threading.Thread(target=self.update, args=(operation,), daemon=True)
                    self.worker.start()
                    next_check = time.monotonic() + 300
                elif time.monotonic() >= next_check:
                    try:
                        self.check()
                        if self.status["state"] == "idle":
                            self.publish(message="")
                    except Exception:
                        logging.exception("Release check failed")
                        self.publish(has_update=False, state="failed", phase="checking", message="暂时无法检查新版本，请稍后刷新")
                    # Public repositories allow 60 unauthenticated API calls/hour.
                    # Each check fetches the release list and its manifest.
                    next_check = time.monotonic() + 300
            self.publish()
            time.sleep(2)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--config", default="/etc/gangl-updater/config.json")
    args = parser.parse_args()
    logging.basicConfig(level=logging.INFO)
    os.umask(0o077)
    config = read_json(args.config)
    lock = open(Path(config["state_dir"]) / "agent.lock", "a")
    fcntl.flock(lock.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    Updater(config).serve()


if __name__ == "__main__":
    main()
