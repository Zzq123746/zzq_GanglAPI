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
import urllib.error
import urllib.parse
import urllib.request

from agent import atomic_json, read_json, utcnow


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
            return run_prune(config, retention)
        except (OSError, RuntimeError, ValueError, KeyError) as error:
            log.warning("旧镜像清理失败 %s", error)
            return {"ok": False, "reason": "旧镜像清理失败，请查看宿主机日志"}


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
    prune = cleanup(config, retention) if docker["available"] else {"skipped": True, "reason": "Docker 状态未知"}
    if prune.get("ok") is False:
        alerts["image_cleanup"] = "warning"
    snapshot = {
        **filesystems.get("system", {}), "checked_at": utcnow(),
        "warn_percent": warn, "critical_percent": critical, "image_retention_days": retention,
        "filesystems": filesystems, "backup_bytes": backup_bytes, "memory": memory,
        "docker": docker, "prune": prune, "alerts": alerts,
        "alert_level": highest_alert("normal", *alerts.values()),
        "notified_at": previous.get("notified_at", ""),
    }
    snapshot["summary"] = alert_summary(snapshot)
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
