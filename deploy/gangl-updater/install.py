#!/usr/bin/env python3
"""Install the one-time host updater beside an existing Compose deployment."""
import argparse
import datetime as dt
import fcntl
import json
import os
from pathlib import Path
import shutil
import subprocess
import uuid

from agent import Updater, atomic_json, read_json


def run(args):
    return subprocess.check_output(args, text=True).strip()


def install_programs(directory):
    for name in ("agent.py", "install.py", "disk_guard.py", "gangl-disk-guard.service", "gangl-disk-guard.timer"):
        target = directory / name
        staged = directory / (name + ".new")
        shutil.copy2(Path(__file__).with_name(name), staged)
        os.replace(staged, target)


def install_units():
    root = Path(__file__).resolve().parent
    shutil.copy2(root / "gangl-disk-guard.service", "/etc/systemd/system/gangl-disk-guard.service")
    shutil.copy2(root / "gangl-disk-guard.timer", "/etc/systemd/system/gangl-disk-guard.timer")


def enable_service(config_path, update_now):
    install_units()
    subprocess.run(["systemctl", "daemon-reload"], check=True)
    try:
        if update_now:
            subprocess.run(["systemctl", "stop", "gangl-updater"], check=True)
            environment = config_path.parent / "environment"
            if environment.exists():
                for line in environment.read_text().splitlines():
                    if line.startswith("GANGL_GITHUB_TOKEN="):
                        os.environ.setdefault("GANGL_GITHUB_TOKEN", line.split("=", 1)[1].strip().strip("\"'"))
            config = read_json(config_path)
            with (Path(config["state_dir"]) / "agent.lock").open("a") as lock:
                fcntl.flock(lock.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
                updater = Updater(config)
                updater.recover_interrupted()
                if (updater.state_dir / "pending.json").exists():
                    raise SystemExit(updater.status["message"])
                updater.update(str(uuid.uuid4()))
                if updater.status["state"] != "succeeded":
                    raise SystemExit(updater.status["message"])
    finally:
        # A failed bootstrap remains retryable and does not leave the worker off.
        try:
            subprocess.run(["systemctl", "enable", "--now", "gangl-disk-guard.timer"], check=True)
            subprocess.run(["systemctl", "start", "--no-block", "gangl-disk-guard.service"], check=True)
        finally:
            subprocess.run(["systemctl", "enable", "--now", "gangl-updater"], check=True)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser()
    parser.add_argument("--container", default="sub2api")
    parser.add_argument("--repository", default="Zzq123746/zzq_GanglAPI")
    parser.add_argument("--image", default="ghcr.io/zzq123746/ganglapi")
    parser.add_argument("--postgres-container", default="sub2api-postgres")
    parser.add_argument("--update-now", action="store_true", help="Install the latest GanglAPI release during first-time setup")
    args = parser.parse_args()
    if os.geteuid() != 0:
        raise SystemExit("Run this installer with sudo.")
    run(["docker", "compose", "version"])
    subprocess.run(["systemctl", "--version"], check=True, stdout=subprocess.DEVNULL)
    config_path = Path("/etc/gangl-updater/config.json")
    if config_path.exists():
        config = read_json(config_path)
        status = Path(config["bridge"]) / "status.json"
        if ((Path(config["state_dir"]) / "pending.json").exists()
                or (status.exists() and read_json(status).get("state") in ("queued", "running"))):
            raise SystemExit("Wait for the current update to finish before upgrading the agent.")
        install_programs(Path("/opt/gangl-updater"))
        if not args.update_now:
            subprocess.run(["systemctl", "restart", "gangl-updater"], check=True)
        enable_service(config_path, args.update_now)
        print("Updater upgraded. Existing configuration retained.")
        return
    app = json.loads(run(["docker", "inspect", args.container]))[0]
    labels = app["Config"].get("Labels") or {}
    project = labels.get("com.docker.compose.project")
    working_dir = labels.get("com.docker.compose.project.working_dir")
    files = labels.get("com.docker.compose.project.config_files", "").split(",")
    service = labels.get("com.docker.compose.service")
    if not all([project, working_dir, service]) or not all(Path(f).is_file() for f in files):
        raise SystemExit("The application must be an existing Compose deployment with accessible source files.")
    run(["docker", "inspect", args.postgres_container])
    uid = int(run(["docker", "exec", args.container, "id", "-u", "sub2api"]))
    gid = int(run(["docker", "exec", args.container, "id", "-g", "sub2api"]))
    state_dir = Path("/var/lib/gangl-updater")
    bridge = Path(working_dir) / ".gangl-updater"
    config_dir = Path("/etc/gangl-updater")
    install_dir = Path("/opt/gangl-updater")
    config_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    state_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    install_dir.mkdir(parents=True, exist_ok=True, mode=0o755)
    if bridge.is_symlink():
        raise SystemExit("Updater bridge must not be a symlink.")
    bridge.mkdir(parents=True, exist_ok=True, mode=0o755)
    os.chown(bridge, uid, gid)
    os.chmod(bridge, 0o755)
    os.chmod(state_dir, 0o700)
    os.chmod(config_dir, 0o700)
    os.chmod(install_dir, 0o755)
    override = state_dir / "compose-updater.json"
    timestamp = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    backup = state_dir / ("installation-" + timestamp)
    backup.mkdir(mode=0o700)
    for index, file in enumerate(files):
        shutil.copy2(file, backup / f"compose-{index}.yaml")
    env = Path(working_dir) / ".env"
    if env.exists():
        shutil.copy2(env, backup / "environment.env")
    atomic_json(backup / "application.json", {"image": app["Image"], "container": args.container, "project": project, "service": service})
    install_programs(install_dir)
    atomic_json(override, {"services": {service: {
        # Keep the exact running image while adding the bridge, even if its tag moved.
        "image": app["Image"],
        "environment": {"GANGL_UPDATER_DIR": "/run/gangl-updater"},
        "volumes": [{"type": "bind", "source": str(bridge), "target": "/run/gangl-updater"}],
    }}})
    atomic_json(config_path, {
        "repository": args.repository, "image_repository": args.image,
        "project": project, "working_dir": working_dir, "compose_files": [f for f in files if f != str(override)],
        "service": service, "postgres_container": args.postgres_container,
        "bridge": str(bridge), "state_dir": str(state_dir), "app_data": "/app/data",
        "initial_version": labels.get("org.opencontainers.image.version", ""),
    })
    environment = config_dir / "environment"
    if not environment.exists():
        environment.write_text("# Private GitHub repositories require a read-only token.\n# GANGL_GITHUB_TOKEN=\n")
        environment.chmod(0o600)
    unit = """[Unit]
Description=GanglAPI managed container updater
After=docker.service network-online.target
Wants=network-online.target
Requires=docker.service

[Service]
Type=simple
User=root
UMask=0077
EnvironmentFile=-/etc/gangl-updater/environment
ExecStart=/usr/bin/python3 /opt/gangl-updater/agent.py --config /etc/gangl-updater/config.json
Restart=always
RestartSec=5
TimeoutStopSec=15

[Install]
WantedBy=multi-user.target
"""
    Path("/etc/systemd/system/gangl-updater.service").write_text(unit)
    cmd = ["docker", "compose", "-p", project]
    for file in files:
        cmd += ["-f", file]
    cmd += ["-f", str(override)]
    subprocess.run(cmd + ["config", "--quiet"], cwd=working_dir, check=True)
    subprocess.run(cmd + ["up", "-d", "--no-deps", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "180", service],
                   cwd=working_dir, check=True)
    enable_service(config_path, args.update_now)
    print("Installed. Open the administrator version menu to check for GanglAPI releases.")
    print("Private image registry login, if needed: docker login ghcr.io")
    print("Config:", config_path)
    print("Backups:", state_dir / "backups")


if __name__ == "__main__":
    main()
