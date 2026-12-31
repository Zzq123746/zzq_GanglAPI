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
import shutil
import subprocess
import urllib.error
import urllib.parse
import urllib.request

from agent import atomic_json, read_json


log = logging.getLogger("gangl.disk_guard")


def utcnow():
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds")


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
    percent = round(usage.used * 100 / usage.total, 1) if usage.total else 100.0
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
    if total and (available_percent <= 5 or swap_percent >= 90):
        level = "critical"
    elif total and (available_percent <= 10 or swap_percent >= 70):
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


def _docker_command(args, timeout=30):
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
            ["du", "-sx", "--bytes", str(path)],
            capture_output=True, text=True, timeout=60, check=False,
        )
        if result.returncode == 0:
            return int(result.stdout.split()[0])
    except (OSError, ValueError, IndexError, subprocess.SubprocessError):
        pass
    return None


def docker_runtime_snapshot(include_volume_sizes=False):
    raw, error = _docker_command(["ps", "-aq"])
    if raw is None:
        return {"available": False, "error": error, "logs": [], "volumes": []}
    container_ids = [line.strip() for line in raw.splitlines() if line.strip()]
    if not container_ids:
        return {"available": True, "logs": [], "volumes": []}
    raw, error = _docker_command(["inspect", *container_ids], timeout=60)
    if raw is None:
        return {"available": False, "error": error, "logs": [], "volumes": []}
    try:
        containers = json.loads(raw)
    except json.JSONDecodeError as decode_error:
        return {"available": False, "error": str(decode_error), "logs": [], "volumes": []}
    logs = []
    volume_names = set()
    for container in containers:
        name = str(container.get("Name", "")).lstrip("/")
        log_path = str(container.get("LogPath", ""))
        if log_path:
            try:
                size = Path(log_path).stat().st_size
            except OSError:
                size = 0
            logs.append({"container": name, "path": log_path, "bytes": size})
        for mount in container.get("Mounts", []):
            if mount.get("Type") == "volume" and mount.get("Name"):
                volume_names.add(str(mount["Name"]))
    volumes = []
    if volume_names:
        raw, error = _docker_command(["volume", "inspect", *sorted(volume_names)], timeout=60)
        if raw is not None:
            try:
                inspected = json.loads(raw)
            except json.JSONDecodeError:
                inspected = []
            for volume in inspected:
                mountpoint = volume.get("Mountpoint", "")
                size = _path_size(mountpoint) if include_volume_sizes and mountpoint else None
                volume_name = str(volume.get("Name", ""))
                lowered = volume_name.lower()
                role = "database" if any(word in lowered for word in ("postgres", "mysql", "mariadb", "database")) else (
                    "redis" if "redis" in lowered else "application"
                )
                volumes.append({"name": volume_name, "role": role, "mountpoint": mountpoint, "bytes": size})
        else:
            volumes.append({"error": error})
    return {
        "available": True,
        "logs": logs,
        "log_bytes": sum(item["bytes"] for item in logs),
        "volumes": volumes,
    }


def _safe_docker_log_path(path):
    root = Path("/var/lib/docker/containers").resolve()
    candidate = Path(path)
    try:
        resolved = candidate.resolve(strict=False)
    except OSError:
        return None
    if resolved == root or root not in resolved.parents or candidate.is_symlink():
        return None
    return candidate


def prune_docker_logs(logs, max_bytes):
    result = {"checked": len(logs), "truncated": 0, "reclaimed_bytes": 0, "errors": []}
    for item in logs:
        if item.get("bytes", 0) <= max_bytes:
            continue
        path = _safe_docker_log_path(item.get("path", ""))
        if path is None:
            result["errors"].append(f"拒绝不安全日志路径: {item.get('path', '')}")
            continue
        try:
            reclaimed = path.stat().st_size
            with path.open("r+b") as stream:
                stream.seek(0)
                stream.truncate(0)
            result["truncated"] += 1
            result["reclaimed_bytes"] += reclaimed
        except OSError as error:
            result["errors"].append(f"{path}: {error}")
    return result


def highest_alert(*levels):
    order = {"normal": 0, "warning": 1, "critical": 2}
    return max(levels, key=lambda level: order.get(level, 0))


def run_prune(retention_days):
    # Docker's -a mode already protects images referenced by running and stopped
    # containers. The age filter keeps recent rollback images available.
    result = subprocess.run(
        ["docker", "image", "prune", "--force", "--all", "--filter", f"until={retention_days * 24}h"],
        capture_output=True, text=True, timeout=300, check=False,
    )
    if result.returncode:
        raise RuntimeError(f"docker image prune failed with exit {result.returncode}")
    reclaimed = ""
    for line in result.stdout.splitlines():
        if "Total reclaimed space:" in line:
            reclaimed = line.rsplit("Total reclaimed space:", 1)[1].strip()
    builder = subprocess.run(
        ["docker", "builder", "prune", "--force", "--filter", f"until={retention_days * 24}h"],
        capture_output=True, text=True, timeout=300, check=False,
    )
    builder_reclaimed = ""
    for line in builder.stdout.splitlines():
        if "Total reclaimed space:" in line:
            builder_reclaimed = line.rsplit("Total reclaimed space:", 1)[1].strip()
    return {
        "ok": True,
        "reclaimed": reclaimed,
        "builder_ok": builder.returncode == 0,
        "builder_reclaimed": builder_reclaimed,
        "builder_error": (builder.stderr or "").strip() if builder.returncode else "",
    }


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
    if previous.get("alert_level") != current["alert_level"]:
        return True
    if current["alert_level"] == "normal":
        return False
    try:
        last = dt.datetime.fromisoformat(previous.get("notified_at", "").replace("Z", "+00:00"))
    except (TypeError, ValueError):
        return True
    return (dt.datetime.now(dt.timezone.utc) - last).total_seconds() >= repeat_minutes * 60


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
    log_max_bytes = integer_env("GANGL_DOCKER_LOG_MAX_MB", 100, 10, 4096) * 1024 * 1024
    snapshot = disk_snapshot(mount_path, warn, critical)
    memory = memory_snapshot()
    docker = docker_runtime_snapshot(
        snapshot["alert_level"] != "normal" or memory["alert_level"] != "normal"
    )
    snapshot.update({
        "warn_percent": warn,
        "critical_percent": critical,
        "image_retention_days": retention,
        "docker_log_max_bytes": log_max_bytes,
        "memory": memory,
        "docker": docker,
    })
    snapshot["alert_level"] = highest_alert(snapshot["alert_level"], memory["alert_level"])

    # Use the updater's lock so pruning never overlaps a backup or image switch.
    lock_path = state_dir / "agent.lock"
    prune = {"ok": False, "skipped": False, "reason": ""}
    lock = lock_path.open("a+")
    try:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            prune["skipped"] = True
            prune["reason"] = "GanglAPI 更新或恢复操作正在运行"
        else:
            prune["logs"] = prune_docker_logs(docker.get("logs", []), log_max_bytes)
            try:
                image_prune = run_prune(retention)
                image_prune["logs"] = prune["logs"]
                prune = image_prune
            except (OSError, subprocess.SubprocessError, RuntimeError) as error:
                prune["reason"] = str(error)
                log.warning("旧 Docker 镜像清理失败: %s", error)
    finally:
        fcntl.flock(lock, fcntl.LOCK_UN)
        lock.close()
    snapshot["prune"] = prune
    notify = should_notify(previous, snapshot, repeat)
    if notify:
        snapshot["notified_at"] = utcnow()
        if snapshot["alert_level"] == "normal":
            message = "VPS 磁盘和内存压力恢复正常"
        elif snapshot["usage_percent"] >= critical:
            message = f"磁盘空间严重不足，当前使用率 {snapshot['usage_percent']}%，剩余 {snapshot['free_bytes'] // (1024 ** 3)} GiB"
        elif snapshot["usage_percent"] >= warn:
            message = f"磁盘空间不足，当前使用率 {snapshot['usage_percent']}%，剩余 {snapshot['free_bytes'] // (1024 ** 3)} GiB"
        elif memory["alert_level"] == "critical":
            message = f"VPS 内存压力严重，剩余内存 {memory['available_percent']}%，Swap 使用率 {memory['swap_used_percent']}%"
        else:
            message = f"VPS 内存压力升高，剩余内存 {memory['available_percent']}%，Swap 使用率 {memory['swap_used_percent']}%"
        if snapshot["alert_level"] == "critical":
            log.error(message)
        elif snapshot["alert_level"] == "warning":
            log.warning(message)
        else:
            log.info(message)
        webhook = os.environ.get("GANGL_DISK_ALERT_WEBHOOK_URL", "").strip()
        if webhook:
            try:
                send_webhook(webhook, snapshot, prune)
            except (OSError, ValueError, urllib.error.URLError, RuntimeError) as error:
                log.warning("磁盘告警通知发送失败: %s", error)
    atomic_json(status_path, snapshot, 0o600)
    log.info(
        "VPS 资源检查完成: 磁盘 %s%% 使用，内存剩余 %s%%，Swap 使用 %s%%，清理结果 %s",
        snapshot["usage_percent"], memory["available_percent"], memory["swap_used_percent"],
        prune.get("reclaimed", "无"),
    )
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
