#!/usr/bin/env python3
"""Host-side disk protection for a GanglAPI Docker deployment.

The guard is intentionally independent from the application container. It runs
from systemd on the host, records the last check, reports threshold changes to
the journal, and prunes only Docker images that are unused by every container.
"""
import argparse
import datetime as dt
import fcntl
import json
import logging
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import urllib.error
import urllib.parse
import urllib.request

from agent import atomic_json, digest, read_json, utcnow


log = logging.getLogger("gangl.disk_guard")


def integer_env(name, default, minimum, maximum):
    try:
        value = int(os.environ.get(name, str(default)))
    except ValueError:
        return default
    return max(minimum, min(maximum, value))


def alert_level(percent, warn, critical):
    if percent >= critical:
        return "critical"
    if percent >= warn:
        return "warning"
    return "normal"


def disk_snapshot(path, warn, critical):
    usage = shutil.disk_usage(path)
    percent = round((usage.total - usage.free) * 100 / usage.total, 1) if usage.total else 100.0
    return {
        "path": str(path),
        "used_bytes": usage.used,
        "free_bytes": usage.free,
        "total_bytes": usage.total,
        "usage_percent": percent,
        "alert_level": alert_level(percent, warn, critical),
        "checked_at": utcnow(),
    }


def _read_meminfo():
    values = {}
    try:
        for line in Path("/proc/meminfo").read_text().splitlines():
            name, _, raw = line.partition(":")
            fields = raw.strip().split()
            if not fields:
                continue
            multiplier = 1024 if len(fields) > 1 and fields[1] == "kB" else 1
            try:
                values[name] = int(fields[0]) * multiplier
            except ValueError:
                continue
    except OSError:
        return {}
    return values


def memory_snapshot():
    values = _read_meminfo()
    total = values.get("MemTotal", 0)
    available = values.get("MemAvailable", values.get("MemFree", 0))
    swap_total = values.get("SwapTotal", 0)
    swap_free = values.get("SwapFree", 0)
    available_percent = round(available * 100 / total, 1) if total else None
    swap_used = max(0, swap_total - swap_free)
    swap_percent = round(swap_used * 100 / swap_total, 1) if swap_total else 0.0
    if not total:
        level = "warning"
    elif available_percent <= 5 or swap_percent >= 90:
        level = "critical"
    elif available_percent <= 10 or swap_percent >= 70:
        level = "warning"
    else:
        level = "normal"
    return {
        "total_bytes": total,
        "available_bytes": available,
        "available_percent": available_percent,
        "swap_total_bytes": swap_total,
        "swap_used_bytes": swap_used,
        "swap_used_percent": swap_percent,
        "alert_level": level,
    }


def _docker_command(args, timeout=10):
    try:
        result = subprocess.run(
            ["docker", *args], capture_output=True, text=True, timeout=timeout, check=False,
        )
    except (OSError, subprocess.SubprocessError) as error:
        return None, str(error)
    if result.returncode:
        return None, (result.stderr or f"docker exited with {result.returncode}").strip()
    return result.stdout, ""


def _path_size(path):
    try:
        result = subprocess.run(
            ["du", "-skx", "--", str(path)],
            capture_output=True, text=True, timeout=20, check=False,
        )
        if result.returncode == 0:
            return int(result.stdout.split()[0]) * 1024
    except (OSError, ValueError, IndexError, subprocess.SubprocessError):
        pass
    return None


def docker_runtime_snapshot(config):
    result = {"available": False, "logs": [], "volumes": []}
    root, _ = _docker_command(["info", "--format", "{{.DockerRootDir}}"])
    result["root"] = (root or "").strip()
    project = "label=com.docker.compose.project=" + config["project"]
    names, _ = _docker_command(["ps", "-a", "--filter", project, "--format", "{{.Names}}"])
    if names is None:
        return result
    names = set(names.splitlines()) | {config["postgres_container"]}
    raw, _ = _docker_command(["inspect", "--type", "container", *sorted(names)])
    if not raw:
        return result
    try:
        containers = json.loads(raw)
    except json.JSONDecodeError:
        return result
    result["available"] = True
    for container in containers:
        name = container["Name"].lstrip("/")
        log_path = container.get("LogPath")
        if log_path:
            try:
                size = Path(log_path).stat().st_size
            except OSError:
                size = None
            result["logs"].append({"container": name, "bytes": size})
        settings = container.get("Config") or {}
        service = (settings.get("Labels") or {}).get("com.docker.compose.service")
        if name == config["postgres_container"]:
            pgdata = next((e[7:] for e in settings.get("Env") or [] if e.startswith("PGDATA=")),
                          "/var/lib/postgresql/data")
            paths = {"database": Path(pgdata), "wal": Path(pgdata) / "pg_wal"}
            result["postgres_running"] = bool(container.get("State", {}).get("Running"))
        elif service == "redis":
            paths = {"redis": Path("/data")}
        elif service == config["service"]:
            paths = {"application": Path(config.get("app_data", "/app/data"))}
        else:
            continue
        # Match PGDATA against actual container paths, including bind mounts,
        # versioned PGDATA under a parent mount and separately mounted WAL.
        mounts = sorted(container.get("Mounts", []), key=lambda m: len(m["Destination"]), reverse=True)
        for role, target in paths.items():
            for mount in mounts:
                dest = Path(mount["Destination"])
                if target != dest and dest not in target.parents:
                    continue
                if mount["Type"] not in ("bind", "volume") or not mount.get("Source"):
                    break
                source = Path(mount["Source"])
                path = source / target.relative_to(dest)
                if ".." in path.parts or path.resolve() != path:
                    break
                result["volumes"].append({"role": role, "mountpoint": str(path),
                                          "type": mount["Type"], "bytes": _path_size(path)})
                break
    return result


def highest_alert(*levels):
    order = {"normal": 0, "warning": 1, "critical": 2}
    return max(levels, key=lambda level: order.get(level, 0))


def docker_output(args):
    output, error = _docker_command(args)
    if output is None:
        raise RuntimeError(error)
    return output


def run_prune(config, retention_days):
    state_path = Path(config["state_dir"]) / "state.json"
    state = read_json(state_path) if state_path.exists() else {}
    repo = config["image_repository"]
    label = "org.opencontainers.image.source=https://github.com/" + config["repository"]
    ids = docker_output(["image", "ls", "--no-trunc", "-q", "--filter", "label=" + label])
    ids = sorted(set(ids.splitlines()))
    result = {"ok": True, "removed": 0, "failed": 0}
    if not ids:
        return result
    protected = {state.get("previous_image")}
    containers = docker_output(["ps", "-aq"]).splitlines()
    if containers:
        protected.update(docker_output(["inspect", "--type", "container", "--format", "{{.Image}}",
                                        *containers]).splitlines())
    cutoff = dt.datetime.now(dt.timezone.utc) - dt.timedelta(days=retention_days)
    images = json.loads(docker_output(["image", "inspect", *ids]))
    for image in sorted(images, key=lambda item: item["Created"]):
        image_id = image["Id"]
        refs = (image.get("RepoTags") or []) + (image.get("RepoDigests") or [])
        if image_id in protected or not re.fullmatch(r"sha256:[a-f0-9]{64}", image_id):
            continue
        if not refs or state.get("image") in refs or not all(r.startswith((repo + ":", repo + "@")) for r in refs):
            continue
        stamp = re.sub(r"[.]\d+", "", image["Created"]).replace("Z", "+00:00")
        if dt.datetime.fromisoformat(stamp) >= cutoff:
            continue
        # No --force: Docker must refuse an image newly referenced since inspection.
        _, error = _docker_command(["image", "rm", "--no-prune", image_id], timeout=15)
        if error:
            result["ok"] = False
            result["failed"] += 1
        else:
            result["removed"] += 1
        if result["removed"] + result["failed"] >= 5:
            break
    return result


BACKUP_LIMIT = 3


def backup_files(directory, service):
    """Only recognize updater-owned backups. Never recursively delete a tree."""
    allowed = r"database\.(dump|json)|compose-updater\.json|compose-\d+\.yaml|environment\.env|app-data-\d+\.tar|completed\.json"
    files = {}
    for path in directory.iterdir():
        if (not re.fullmatch(allowed, path.name) or path.is_symlink()
                or not path.is_file() or path.stat().st_nlink != 1 or path.is_mount()):
            return None
        files[path.name] = path.stat().st_size
    if not (files.get("database.dump", 0) >= 32 and files.get("database.json")
            and files.get("compose-updater.json") and files.get("compose-0.yaml")):
        return None
    if "completed.json" in files:
        if read_json(directory / "completed.json") != {k: v for k, v in files.items() if k != "completed.json"}:
            return None
    else:
        # Older updaters wrote the data archive last. Without it there is
        # no reliable way to distinguish a complete set from an interrupted one.
        archives = [directory / name for name in files if name.endswith(".tar")]
        if not archives:
            return None
        for archive in archives:
            with archive.open("rb") as stream:
                stream.seek(-1024, os.SEEK_END)
                if stream.read() != bytes(1024):
                    return None
    if service not in read_json(directory / "compose-updater.json")["services"]:
        return None
    dump = directory / "database.dump"
    with dump.open("rb") as stream:
        if stream.read(5) != b"PGDMP":
            return None
    return files


def rotate_backups(config):
    state = Path(config["state_dir"])
    root = state / "backups"
    result = {"removed": 0, "failed": 0, "skipped": 0}
    if not root.exists():
        return result
    if root.resolve() != root or not root.is_dir():
        raise ValueError("unsafe backup path")
    items = []
    for directory in root.iterdir():
        if not re.fullmatch(r"[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}", directory.name):
            continue
        if directory.is_symlink() or not directory.is_dir() or directory.is_mount():
            result["skipped"] += 1
            continue
        if any((directory / marker).exists() for marker in ("restored.json", "before-activation.json")):
            result["skipped"] += 1
            continue
        items.append(directory)
    # Ignore incomplete sets before deciding whether to hash multi-GiB
    # dumps. Interrupted updates must not cause a full scan every 5 min.
    candidates = []
    for directory in sorted(items, key=lambda p: p.stat().st_mtime_ns, reverse=True):
        try:
            files = backup_files(directory, config["service"])
            if files:
                candidates.append((directory, files))
            else:
                result["skipped"] += 1
        except (OSError, KeyError, ValueError, TypeError):
            result["failed"] += 1
    if len(candidates) <= BACKUP_LIMIT:
        return result
    current = read_json(state / "state.json").get("backup")
    if not current or Path(current).parent != root or not Path(current).is_dir():
        raise ValueError("cannot identify current rollback backup")
    if all(directory == Path(current) for directory, _ in candidates[BACKUP_LIMIT:]):
        return result
    verified = 0
    for directory, files in candidates:
        try:
            if digest(directory / "database.dump") != read_json(directory / "database.json")["sha256"]:
                result["skipped"] += 1
                continue
            verified += 1
            if verified <= BACKUP_LIMIT or directory == Path(current):
                continue
            for name in files:
                (directory / name).unlink()
            directory.rmdir()
            result["removed"] += 1
        except (OSError, KeyError, ValueError, TypeError):
            result["failed"] += 1
    return result


def cleanup(config, retention):
    state = Path(config["state_dir"])
    busy = {"skipped": True, "reason": "更新或恢复操作尚未结束"}
    with (state / "maintenance.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return busy
        if any((state / name).exists() for name in ("pending.json", "activation.json")):
            return busy
        try:
            result = run_prune(config, retention)
        except (OSError, RuntimeError, ValueError, KeyError) as error:
            log.warning("旧镜像清理失败 %s", error)
            result = {"ok": False, "reason": "旧镜像清理失败，请查看宿主机日志"}
        try:
            result["backups"] = rotate_backups(config)
        except (OSError, ValueError, TypeError, AttributeError) as error:
            log.warning("备份轮换失败 %s", error)
            result["backups"] = {"failed": 1}
        return result


def send_webhook(url, snapshot, prune):
    if not url:
        return
    parsed = urllib.parse.urlparse(url)
    if parsed.scheme not in ("http", "https") or not parsed.netloc:
        raise ValueError("GANGL_DISK_ALERT_WEBHOOK_URL must be an HTTP(S) URL")
    body = json.dumps({"event": "ganglapi_disk_guard", "disk": snapshot, "prune": prune}).encode()
    request = urllib.request.Request(url, data=body, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=10) as response:
        if response.status < 200 or response.status >= 300:
            raise RuntimeError(f"disk alert webhook returned {response.status}")


def should_notify(previous, current, repeat_minutes):
    if previous.get("webhook_failed"):
        return True
    if current["alert_level"] == "normal":
        return previous.get("alert_level", "normal") != "normal"
    if previous.get("alerts") != current["alerts"]:
        return True
    try:
        last = dt.datetime.fromisoformat(previous.get("notified_at", "").replace("Z", "+00:00"))
        return (dt.datetime.now(dt.timezone.utc) - last).total_seconds() >= repeat_minutes * 60
    except (TypeError, ValueError):
        return True


def alert_summary(snapshot):
    """Produce a compact administrator message without host paths or Docker metadata."""
    labels = {"system": "系统", "docker": "Docker", "database": "数据库", "wal": "WAL",
              "application": "应用", "redis": "Redis", "backups": "备份"}
    problems = {"postgres_stopped": "数据库容器已停止", "image_cleanup": "旧镜像清理失败",
                "backup_cleanup": "备份轮换失败，已保留无法确认的备份",
                "database_path_unknown": "未找到数据库数据目录"}
    filesystems = snapshot["filesystems"]
    groups = {}
    details = []
    for key in snapshot["alerts"]:
        if key in filesystems:
            disk = filesystems[key]
            try:
                device = os.stat(disk["path"]).st_dev
            except OSError:
                device = key
            groups.setdefault(device, []).append(key)
        elif key == "memory":
            memory = snapshot["memory"]
            if memory["available_percent"] is None:
                details.append("无法读取内存信息")
            else:
                details.append(f"可用内存 {memory['available_percent']}%，Swap 已用 {memory['swap_used_percent']}%")
        elif key in problems:
            details.append(problems[key])
        else:
            details.append("无法读取" + labels.get(key.split("_")[0], "主机") + "用量")
    for keys in groups.values():
        disk = filesystems[keys[0]]
        names = "、".join(labels[k] for k in keys)
        details.append(f"{names}分区已用 {disk['usage_percent']}%，剩余 {disk['free_bytes'] / 1024 ** 3:.2f} GiB")
    if not details:
        return ""
    title = "VPS 严重告警" if snapshot["alert_level"] == "critical" else "VPS 预警"
    return title + " · " + "。".join(details)


def disk_protection(filesystems, previous, complete):
    # Hysteresis across checks/reboots. A missing mount cannot certify recovery.
    high = max((f["usage_percent"] for f in filesystems.values()), default=0)
    if complete and high < 75:
        return "normal"
    if high >= 90 or previous == "paused":
        return "paused"
    if high >= 85 or previous == "pelican":
        return "pelican"
    return "normal"


def image_footprint():
    output, _ = _docker_command(["system", "df", "--format", "{{json .}}"], timeout=20)
    for line in (output or "").splitlines():
        try:
            row = json.loads(line)
            if row["Type"] == "Images" and re.fullmatch(r"[0-9.]+ ?[kKMGTPE]?B", row["Size"]):
                return row["Size"]
        except (TypeError, ValueError, KeyError):
            continue
    return None


def public_snapshot(snapshot):
    # Do not expose container names, paths, command output or backup identifiers.
    disks = {}
    for role, item in snapshot["filesystems"].items():
        try:
            device = os.stat(item["path"]).st_dev
        except OSError:
            device = role
        entry = disks.setdefault(device, {"roles": [], **{
            k: item[k] for k in ("free_bytes", "total_bytes", "usage_percent")
        }})
        entry["roles"].append(role)
    docker = snapshot["docker"]
    sizes = {v["role"]: v["bytes"] for v in docker["volumes"]}
    logs = [entry["bytes"] for entry in docker.get("logs", [])]
    if logs and None not in logs:
        sizes["logs"] = sum(logs)
    sizes["backups"] = snapshot["backup_bytes"]
    prune = snapshot["prune"]
    rotation = prune.get("backups", {})
    return {
        "schema": 1,
        **{k: snapshot[k] for k in ("checked_at", "alert_level", "summary", "protection",
                                   "image_retention_days", "memory", "last_cleanup")},
        "disks": sorted(disks.values(), key=lambda d: -d["usage_percent"]),
        "sizes": sizes, "postgres_running": docker.get("postgres_running"),
        "images": snapshot["images"],
        "cleanup": {
            "skipped": prune.get("skipped", False), "reason": prune.get("reason", ""),
            "image_error": prune.get("ok") is False,
            "backup_error": bool(rotation.get("failed")),
            "protected": rotation.get("skipped", 0),
            "images": prune.get("removed", 0), "backups": rotation.get("removed", 0),
            "backup_limit": BACKUP_LIMIT,
        },
    }


def write_bridge(bridge, snapshot):
    # The application owns this shared directory. Create a fresh inode as
    # root, then rename, without opening an application-controlled file.
    temporary = tempfile.NamedTemporaryFile(mode="w", dir=bridge, delete=False)
    try:
        with temporary as stream:
            json.dump(public_snapshot(snapshot), stream, ensure_ascii=False)
            os.fchmod(stream.fileno(), 0o644)
        os.replace(temporary.name, Path(bridge) / "resources.json")
    except OSError:
        Path(temporary.name).unlink(missing_ok=True)
        raise


def guard(config_path, mount_path="/"):
    config = read_json(config_path)
    state_dir = Path(config["state_dir"])
    state_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    status_path = state_dir / "disk-status.json"
    previous = read_json(status_path) if status_path.exists() else {}
    warn = integer_env("GANGL_DISK_WARN_PERCENT", 80, 50, 98)
    critical = integer_env("GANGL_DISK_CRITICAL_PERCENT", 90, warn + 1, 99)
    retention = integer_env("GANGL_DISK_IMAGE_RETENTION_DAYS", 7, 1, 365)
    repeat = integer_env("GANGL_DISK_ALERT_REPEAT_MINUTES", 360, 15, 10080)
    memory = memory_snapshot()
    docker = docker_runtime_snapshot(config)
    prune = cleanup(config, retention) if docker["available"] else {"skipped": True, "reason": "Docker 状态未知"}
    backups = state_dir / "backups"
    backup_bytes = _path_size(backups) if backups.exists() else 0
    paths = {"system": mount_path, "backups": backups if backups.exists() else state_dir}
    alerts = {}
    if not docker.get("available") or not docker.get("root"):
        alerts["docker_unavailable"] = "warning"
    else:
        paths["docker"] = docker["root"]
    if docker.get("postgres_running") is False:
        alerts["postgres_stopped"] = "critical"
    if backup_bytes is None:
        alerts["backup_size_unknown"] = "warning"
    for volume in docker["volumes"]:
        role = volume["role"]
        paths[role] = volume["mountpoint"]
        if volume["bytes"] is None:
            alerts[role + "_size_unknown"] = "warning"
    if "database" not in paths:
        alerts["database_path_unknown"] = "warning"
    filesystems = {}
    for role, path in paths.items():
        try:
            disk = disk_snapshot(path, warn, critical)
        except OSError:
            alerts[role + "_unavailable"] = "warning"
            continue
        filesystems[role] = disk
        if disk["alert_level"] != "normal":
            alerts[role] = disk["alert_level"]
    if memory["alert_level"] != "normal":
        alerts["memory"] = memory["alert_level"]
    if prune.get("ok") is False:
        alerts["image_cleanup"] = "warning"
    rotated = prune.get("backups", {})
    if rotated.get("failed"):
        alerts["backup_cleanup"] = "warning"
    previous_roles = previous.get("filesystems", {}).keys()
    complete = (len(filesystems) == len(paths) and {"system", "docker", "database"} <= filesystems.keys()
                and previous_roles <= filesystems.keys())
    # Keep the set of affected mounts until each has confirmed recovery.
    required = set(previous.get("required_roles", [])) | previous_roles | filesystems.keys()
    protection = disk_protection(filesystems, previous.get("protection"), complete and required <= filesystems.keys())
    if protection != "normal":
        for role in required - filesystems.keys():
            if role != "database" or "database_path_unknown" not in alerts:
                alerts[role + "_unavailable"] = "warning"
    last = previous.get("last_cleanup")
    if rotated.get("removed") or prune.get("removed"):
        last = {"at": utcnow(), "images": prune.get("removed", 0), "backups": rotated.get("removed", 0)}
    snapshot = {
        "images": image_footprint() if docker["available"] else None,
        "last_cleanup": last, "protection": protection,
        "required_roles": sorted(required) if protection != "normal" else [],
        **filesystems.get("system", {}), "checked_at": utcnow(),
        "warn_percent": warn, "critical_percent": critical, "image_retention_days": retention,
        "filesystems": filesystems, "backup_bytes": backup_bytes, "memory": memory,
        "docker": docker, "prune": prune, "alerts": alerts,
        "alert_level": highest_alert("normal", *alerts.values()),
        "notified_at": previous.get("notified_at", ""),
    }
    snapshot["summary"] = alert_summary(snapshot)
    if config.get("bridge"):
        try:
            write_bridge(config["bridge"], snapshot)
        except OSError:
            log.exception("无法更新 VPS 资源面板")
    if should_notify(previous, snapshot, repeat):
        snapshot["notified_at"] = utcnow()
        message = snapshot["summary"] or "VPS 资源恢复正常"
        log.log({"critical": logging.ERROR, "warning": logging.WARNING, "normal": logging.INFO}
                [snapshot["alert_level"]], "%s", message)
        webhook = os.environ.get("GANGL_DISK_ALERT_WEBHOOK_URL", "").strip()
        if webhook:
            try:
                send_webhook(webhook, snapshot, prune)
            except (OSError, ValueError, urllib.error.URLError, RuntimeError):
                snapshot["webhook_failed"] = True
                log.warning("资源告警通知发送失败，下次检查将重试")
    atomic_json(status_path, snapshot, 0o600)
    log.info("VPS 资源检查完成，状态 %s，已清理旧镜像 %d 个，跳过原因 %s",
             snapshot["alert_level"], prune.get("removed", 0), prune.get("reason", "无"))
    return snapshot


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--config", default="/etc/gangl-updater/config.json")
    parser.add_argument("--path", default=os.environ.get("GANGL_DISK_CHECK_PATH", "/"))
    args = parser.parse_args()
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    os.umask(0o077)
    guard(Path(args.config), args.path)


if __name__ == "__main__":
    main()
