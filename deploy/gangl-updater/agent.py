#!/usr/bin/env python3
"""Host-side GanglAPI image updater. The web app can only request a trusted release."""
import argparse
import copy
import datetime as dt
import fcntl
import functools
import hashlib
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
import uuid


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


def maintenance(operation):
    """Coordinate with the disk guard only during operations that need images."""
    @functools.wraps(operation)
    def locked(self, *args, **kwargs):
        with (self.state_dir / "maintenance.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            return operation(self, *args, **kwargs)
    return locked


class InsufficientSpace(RuntimeError):
    pass


def check_failure(error):
    if isinstance(error, urllib.error.HTTPError):
        headers = error.headers or {}
        if error.code == 429 or (error.code == 403 and (
                headers.get("X-RateLimit-Remaining") == "0" or headers.get("Retry-After"))):
            delay = 300
            for key, offset in (("Retry-After", 0), ("X-RateLimit-Reset", int(time.time()))):
                try:
                    delay = max(delay, int(headers.get(key, "")) - offset)
                except ValueError:
                    pass
            delay = min(delay, 86400)
            return f"GitHub 暂时限制版本查询，约 {(delay + 59) // 60} 分钟后自动重试", delay
        if error.code in (401, 403):
            return f"GitHub 拒绝版本查询（HTTP {error.code}），请检查 VPS 更新服务的仓库读取权限", 300
        return f"GitHub 版本查询失败（HTTP {error.code}），5 分钟后自动重试", 300
    if isinstance(error, (urllib.error.URLError, TimeoutError)):
        return "VPS 无法连接 GitHub，5 分钟后自动重试", 300
    return "暂时无法检查新版本，请查看 VPS 上的 gangl-updater 日志", 300


class GitHub:
    def __init__(self, repository, token=""):
        if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repository):
            raise ValueError("Invalid repository")
        self.repository = repository
        self.token = token
        self.cached_asset = None
        self.cached_manifest = None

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
            asset = assets[0]
            key = (asset["url"], asset.get("id"), asset.get("updated_at"), image_repository)
            if key == self.cached_asset:
                data = self.cached_manifest.copy()
            else:
                data = validate_manifest(self.get(asset["url"], asset=True), self.repository, image_repository)
                if all(key):
                    self.cached_asset, self.cached_manifest = key, data.copy()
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


def release_label(release):
    return f"{release['version']}-r{release['sequence']}"


def digest(path):
    checksum = hashlib.sha256()
    with path.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(block)
    return checksum.hexdigest()


def dispatch_sync(token):
    # No caller-controlled endpoint, workflow, ref, or inputs. Never redirect
    # this credential to an asset host or a different repository.
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args):
            raise ValueError("Unexpected dispatch redirect")

    endpoint = "https://api.github.com/repos/Zzq123746/zzq_GanglAPI/actions/workflows/gangl-upstream.yml/dispatches"
    request = urllib.request.Request(endpoint, data=b'{"ref":"main"}', headers={
        "User-Agent": "GanglAPI-Sync-Watchdog", "Content-Type": "application/json",
        "Authorization": "Bearer " + token, "Accept": "application/vnd.github+json",
    })
    with urllib.request.build_opener(NoRedirect()).open(request, timeout=15) as response:
        if response.status not in (200, 204):
            raise RuntimeError("Sync dispatch failed")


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
        self.dispatch_token = os.environ.pop("GANGL_SYNC_DISPATCH_TOKEN", "")
        self.state = read_json(self.state_path) if self.state_path.exists() else {}

    def command(self, args, timeout=120, stdout=None, stdin=subprocess.DEVNULL):
        result = self.run_command(args, cwd=self.config["working_dir"], stdin=stdin,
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

    def resource_alert(self):
        path = self.state_dir / "disk-status.json"
        try:
            if time.time() - path.stat().st_mtime > 900:
                return "VPS 资源检查已超过 15 分钟未更新，请检查 gangl-disk-guard.timer"
            data = read_json(path)
            return str(data.get("summary", ""))[:512]
        except FileNotFoundError:
            return ""
        except (OSError, ValueError, AttributeError):
            return "无法读取 VPS 资源检查结果，请检查 gangl-disk-guard.service"

    def publish(self, **fields):
        with self.lock:
            self.status.update(fields)
            self.status["updated_at"] = utcnow()
            self.status["resource_alert"] = self.resource_alert()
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
        self.publish(current_version=version, latest_version=release_label(release) if release else version,
                     has_update=has_update, release_url=release.get("release_url", "") if release else "")
        if self.status["state"] == "failed" and self.status["phase"] == "checking":
            self.publish(state="idle", phase="idle", message="")

    def watchdog(self):
        if not self.release or self.config["repository"] != "Zzq123746/zzq_GanglAPI":
            return
        token = self.dispatch_token
        official = self.github.get("https://api.github.com/repos/Wei-Shaw/sub2api/releases/latest")
        tag = official.get("tag_name", "")
        if official.get("prerelease") or official.get("draft") or not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
            raise ValueError("Invalid stable release")
        state = "enabled" if token else "monitoring"
        if token and tuple(map(int, tag[1:].split("."))) > tuple(map(int, self.release["version"].split("."))):
            marker = self.state_dir / "last-dispatch.json"
            last = read_json(marker) if marker.exists() else {}
            if time.time() - last.get("time", 0) >= 1800:
                # Let normal cloud checks and any running upgrade finish first.
                runs = self.github.get("https://api.github.com/repos/Zzq123746/zzq_GanglAPI/actions/runs?per_page=30")
                for run in runs["workflow_runs"]:
                    if run["path"] not in (".github/workflows/gangl-upstream.yml", ".github/workflows/gangl-release.yml"):
                        continue
                    if run["head_branch"] not in ("main", "upstream/" + tag):
                        continue
                    when = dt.datetime.fromisoformat(run["created_at"].replace("Z", "+00:00")).timestamp()
                    if time.time() - when < (5400 if run["status"] != "completed" else 900):
                        break
                else:
                    dispatch_sync(token)
                    atomic_json(marker, {"time": time.time(), "tag": tag})
                    state = "triggered"
        self.publish(watchdog=state)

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

    def postgres(self, script, *args, stdin=subprocess.DEVNULL, stdout=None):
        return self.command(["docker", "exec", "-i", self.config["postgres_container"],
                             "sh", "-ec", script, "gangl", *args],
                            timeout=900, stdin=stdin, stdout=stdout)

    def check_space(self, docker=False):
        reserve = 2 * 1024 ** 3
        backups = self.state_dir / "backups"
        destination = backups if backups.exists() else self.state_dir
        if docker:
            root = self.command(["docker", "info", "--format", "{{.DockerRootDir}}"]).decode().strip()
            if not root or shutil.disk_usage(root).free < reserve:
                raise InsufficientSpace("Docker 分区可用空间不足 2 GiB，已暂停下载镜像")
            if shutil.disk_usage(destination).free < reserve:
                raise InsufficientSpace("备份分区可用空间不足 2 GiB，已暂停更新")
            return
        environment = read_json(self.override)["services"][self.config["service"]].get("environment", {})
        size = self.postgres(
            'exec psql -XAt -U "${POSTGRES_USER:-postgres}" -d "${1:-${POSTGRES_DB:-sub2api}}" '
            '-c "SELECT pg_database_size(current_database())"', environment.get("DATABASE_DBNAME", ""))
        estimate = int(size)
        for mount in self.container().get("Mounts", []):
            if mount.get("Destination") == self.config.get("app_data", "/app/data"):
                estimate += int(self.command(["du", "-sb", "--", mount["Source"]]).split()[0])
        if shutil.disk_usage(destination).free < estimate + reserve:
            raise InsufficientSpace("备份分区空间不足以容纳数据库、站点文件及 2 GiB 预留空间，已暂停更新")

    def backup(self, operation):
        destination = self.state_dir / "backups" / operation
        destination.mkdir(parents=True, mode=0o700)
        with (destination / "database.dump").open("xb") as out:
            environment = read_json(self.override)["services"][self.config["service"]].get("environment", {})
            database = environment.get("DATABASE_DBNAME", "")
            self.postgres('exec pg_dump -U "${POSTGRES_USER:-postgres}" -d "${1:-${POSTGRES_DB:-sub2api}}" -Fc',
                          database, stdout=out)
            out.flush()
            os.fsync(out.fileno())
        if (destination / "database.dump").stat().st_size < 32:
            raise RuntimeError("Database backup is empty")
        with (destination / "database.dump").open("rb") as source:
            self.postgres("exec pg_restore --list", stdin=source, stdout=subprocess.DEVNULL)
        atomic_json(destination / "database.json", {"sha256": digest(destination / "database.dump")})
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
        # Only complete sets may displace an older recovery point.
        atomic_json(destination / "completed.json",
                    {p.name: p.stat().st_size for p in destination.iterdir()})
        return destination

    def recovery_dir(self, operation):
        if not re.fullmatch(r"[a-zA-Z0-9-]{1,80}", operation):
            raise ValueError("Invalid operation ID")
        if (self.state_dir / "pending.json").exists():
            raise RuntimeError("Finish interrupted update recovery first")
        return self.state_dir / "backups" / operation

    @maintenance
    def restore_copy(self, operation):
        directory = self.recovery_dir(operation)
        archive = directory / "database.dump"
        if digest(archive) != read_json(directory / "database.json")["sha256"]:
            raise ValueError("Backup checksum mismatch")
        name = "gangl_restore_" + uuid.uuid4().hex
        self.postgres('exec createdb -U "${POSTGRES_USER:-postgres}" -T template0 "$1"', name)
        print("Isolated database:", name, flush=True)
        with archive.open("rb") as source:
            self.postgres('exec pg_restore -U "${POSTGRES_USER:-postgres}" -d "$1" --exit-on-error --single-transaction',
                          name, stdin=source)
        atomic_json(directory / "restored.json", {"database": name})
        return name

    @maintenance
    def activate_copy(self, operation, confirm):
        directory = self.recovery_dir(operation)
        name = read_json(directory / "restored.json")["database"]
        if not re.fullmatch(r"gangl_restore_[0-9a-f]{32}", name) or confirm != name:
            raise ValueError("Confirm the exact isolated database name")
        original = read_json(self.override)
        updated = copy.deepcopy(original)
        app = updated["services"][self.config["service"]]
        if app["environment"].get("DATABASE_DBNAME") == name:
            raise ValueError("Recovery database already active")
        app["environment"]["DATABASE_DBNAME"] = name
        image = self.container()["Image"]
        # Preserve both databases. Only change the application connection.
        atomic_json(directory / "before-activation.json", original)
        pending = self.state_dir / "activation.json"
        atomic_json(pending, {"override": original, "image": image})
        try:
            atomic_json(self.override, updated)
            self.recreate()
            self.wait_healthy(image)
            actual = self.container()["Config"]["Env"]
            if "DATABASE_DBNAME=" + name not in actual:
                raise RuntimeError("Application did not select the recovery database")
            pending.unlink()
        except Exception:
            self.recover_activation()
            raise

    def recover_activation(self):
        pending = self.state_dir / "activation.json"
        if pending.exists():
            saved = read_json(pending)
            atomic_json(self.override, saved["override"])
            self.recreate()
            self.wait_healthy(saved["image"])
            pending.unlink()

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

    @maintenance
    def update(self, operation):
        old_override = None
        old_image = None
        backup = None
        try:
            self.publish(state="running", phase="checking", message="正在检查 GanglAPI 发布版本", operation_id=operation, backup_ready=False)
            self.check()
            if not self.status["has_update"]:
                self.publish(state="succeeded", phase="complete", message="当前已是最新发布版本")
                return
            target = copy.deepcopy(self.release)
            ref = target["image_repository"] + "@" + target["image_digest"]
            self.check_space(docker=True)
            self.publish(phase="pulling", message="正在下载 GanglAPI 镜像")
            self.command(["docker", "pull", ref], timeout=900)
            image = json.loads(self.command(["docker", "image", "inspect", ref]))[0]
            labels = image.get("Config", {}).get("Labels") or {}
            if labels.get("org.opencontainers.image.revision") != target["commit"] or labels.get("org.opencontainers.image.source") != "https://github.com/" + self.config["repository"]:
                raise RuntimeError("Image provenance does not match the release")
            self.check_space()
            current = self.container()
            old_image = current["Image"]
            old_override = read_json(self.override)
            journal = {"operation": operation, "old_override": old_override, "old_image": old_image,
                       "target": target, "phase": "stopping"}
            atomic_json(self.state_dir / "pending.json", journal)
            self.publish(phase="backing_up", message="正在备份数据库和站点文件")
            self.command(self.compose() + ["stop", "-t", "45", self.config["service"]], timeout=70)
            backup = self.backup(operation)
            self.publish(backup_ready=True)
            journal.update(phase="backed_up", backup=str(backup))
            atomic_json(self.state_dir / "pending.json", journal)
            next_override = copy.deepcopy(old_override)
            service = next_override["services"][self.config["service"]]
            service["image"] = ref
            driver = current.get("HostConfig", {}).get("LogConfig", {})
            if driver.get("Type") == "json-file" and not (driver.get("Config") or {}).get("max-size"):
                service["logging"] = {"driver": "json-file", "options": {"max-size": "10m", "max-file": "3"}}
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
                         current_version=release_label(target), has_update=False)
        except InsufficientSpace as error:
            logging.warning("Update stopped before shutdown: %s", error)
            self.publish(state="failed", phase="failed", message=str(error))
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

    @maintenance
    def recover_interrupted(self):
        self.recover_activation()
        pending = self.state_dir / "pending.json"
        if not pending.exists():
            return
        journal = read_json(pending)
        target = journal["target"]
        self.publish(operation_id=journal.get("operation", ""), backup_ready=bool(journal.get("backup")
                     and (Path(journal["backup"]) / "database.json").exists()))
        try:
            container = self.container()
            labels = container["Config"].get("Labels") or {}
            if labels.get("org.opencontainers.image.revision") == target["commit"] and container["State"].get("Health", {}).get("Status") == "healthy":
                self.state = {"sequence": target["sequence"], "commit": target["commit"], "version": target["version"],
                              "previous_image": journal["old_image"], "backup": journal.get("backup", ""),
                              "image": target["image_repository"] + "@" + target["image_digest"]}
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
        next_check = next_watchdog = 0
        while True:
            active = self.worker and self.worker.is_alive()
            if not active and not (self.state_dir / "pending.json").exists():
                operation = self.take_request()
                if operation:
                    self.worker = threading.Thread(target=self.update, args=(operation,), daemon=True)
                    self.worker.start()
                    next_check = time.monotonic() + 300
                elif time.monotonic() >= next_check:
                    retry_delay = 300
                    try:
                        self.check()
                        if self.status["state"] == "idle":
                            self.publish(message="")
                    except Exception as error:
                        logging.exception("Release check failed")
                        message, retry_delay = check_failure(error)
                        self.publish(has_update=False, state="failed", phase="checking", message=message)
                    else:
                        if time.monotonic() >= next_watchdog:
                            try:
                                self.watchdog()
                            except Exception:
                                logging.exception("Backup upstream check failed")
                                self.publish(watchdog="failed")
                            next_watchdog = time.monotonic() + 900
                    next_check = time.monotonic() + retry_delay
            self.publish()
            time.sleep(2)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--config", default="/etc/gangl-updater/config.json")
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--restore-copy", metavar="OPERATION")
    action.add_argument("--activate-copy", metavar="OPERATION")
    parser.add_argument("--confirm-database", metavar="NAME")
    args = parser.parse_args()
    logging.basicConfig(level=logging.INFO)
    os.umask(0o077)
    config = read_json(args.config)
    lock = open(Path(config["state_dir"]) / "agent.lock", "a")
    fcntl.flock(lock.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    updater = Updater(config)
    if args.restore_copy:
        updater.restore_copy(args.restore_copy)
    elif args.activate_copy:
        updater.activate_copy(args.activate_copy, args.confirm_database)
    else:
        updater.serve()


if __name__ == "__main__":
    main()
