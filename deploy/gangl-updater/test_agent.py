import copy
import fcntl
import json
import os
from pathlib import Path
import tempfile
import time
import unittest
import urllib.error
from unittest.mock import patch

from agent import GitHub, Updater, atomic_json, check_failure, digest, read_json, validate_manifest
from install import enable_service


def manifest():
    return {"schema": 1, "application": "ganglapi", "repository": "Zzq123746/zzq_GanglAPI",
            "image_repository": "ghcr.io/zzq123746/ganglapi", "image_digest": "sha256:" + "a" * 64,
            "commit": "b" * 40, "version": "0.2.27", "sequence": 2}


class AgentTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        root = Path(self.temporary.name)
        self.bridge = root / "bridge"
        self.bridge.mkdir()
        self.config = {"repository": "Zzq123746/zzq_GanglAPI", "image_repository": "ghcr.io/zzq123746/ganglapi",
                       "bridge": str(self.bridge), "state_dir": str(root), "working_dir": str(root),
                       "project": "sub2api", "service": "sub2api", "compose_files": [str(root / "compose.yaml")],
                       "postgres_container": "sub2api-postgres"}
        self.agent = Updater(self.config)
        atomic_json(self.agent.override, {"services": {"sub2api": {"image": "old", "environment": {"GANGL_UPDATER_DIR": "/run/gangl-updater"}}}})

    def test_release_validation_rejects_wrong_repository_and_unpinned_images(self):
        validate_manifest(manifest(), self.config["repository"], self.config["image_repository"])
        for field, value in [("image_repository", "attacker/image"), ("repository", "someone/else"), ("image_digest", "latest"),
                             ("commit", "main"), ("version", "latest"), ("sequence", "2")]:
            data = manifest()
            data[field] = value
            with self.assertRaises(ValueError):
                validate_manifest(data, self.config["repository"], self.config["image_repository"])

    def test_designated_latest_release_wins_over_an_outdated_listing(self):
        github = GitHub(self.config["repository"])
        latest = {"tag_name": "gangl-v0.2.27-r2", "html_url": "https://github.com/release",
                  "assets": [{"name": "gangl-update.json", "url": "https://api.github.com/asset"}]}
        with patch.object(github, "get", side_effect=[latest, manifest()]) as get:
            result = github.latest(self.config["image_repository"])
        self.assertEqual(result["version"], "0.2.27")
        self.assertTrue(get.call_args_list[0].args[0].endswith("/releases/latest"))
        self.assertEqual(get.call_count, 2)

    def test_other_release_types_fall_back_to_the_custom_release_listing(self):
        github = GitHub(self.config["repository"])
        release = {"tag_name": "gangl-v0.2.27-r2", "html_url": "https://github.com/release",
                   "assets": [{"name": "gangl-update.json", "url": "https://api.github.com/asset"}]}
        with patch.object(github, "get", side_effect=[{"tag_name": "v0.2.28"}, [release], manifest()]):
            self.assertEqual(github.latest(self.config["image_repository"])["sequence"], 2)

    def test_reuse_only_unchanged_verified_manifest(self):
        github = self.agent.github
        release = {"tag_name": "gangl-v0.2.27-r2", "html_url": "https://github.com/release",
                   "assets": [{"name": "gangl-update.json", "id": 10, "updated_at": "now",
                               "url": "https://api.github.com/asset"}]}
        changed = copy.deepcopy(release)
        changed["assets"][0]["updated_at"] = "later"
        with patch.object(github, "get", side_effect=[release, manifest(), release, changed, {}]) as get:
            self.agent.github.latest(self.config["image_repository"])["sequence"] = 123
            self.assertEqual(github.latest(self.config["image_repository"])["sequence"], 2)
            with self.assertRaises(ValueError):
                github.latest(self.config["image_repository"])
            self.assertEqual(get.call_count, 5)

    def test_missing_latest_release_and_api_errors_are_distinguished(self):
        github = GitHub(self.config["repository"])
        for code in [404, 403]:
            error = urllib.error.HTTPError("https://api.github.com/", code, "unavailable", {}, None)
            with patch.object(github, "get", side_effect=[error, []]):
                if code == 404:
                    self.assertIsNone(github.latest(self.config["image_repository"]))
                else:
                    with self.assertRaises(urllib.error.HTTPError):
                        github.latest(self.config["image_repository"])

    def test_check_failure_respects_rate_limit_and_distinguishes_denied_access(self):
        error = urllib.error.HTTPError("https://api.github.com/", 403, "error", {"Retry-After": "800"}, None)
        message, delay = check_failure(error)
        self.assertIn("限制", message)
        self.assertEqual(delay, 800)
        access = urllib.error.HTTPError("https://api.github.com/", 403, "error", {}, None)
        self.assertIn("读取权限", check_failure(access)[0])
        self.assertIn("无法连接", check_failure(TimeoutError())[0])

    def test_only_command_is_a_request_id(self):
        atomic_json(self.bridge / "request.json", {"id": "abc-123"})
        self.assertEqual(self.agent.take_request(), "abc-123")
        for body in [{"id": "../escape"}, {"id": "ok", "image": "attacker/image"}, {"id": 42}, []]:
            atomic_json(self.bridge / "request.json", body)
            self.assertIsNone(self.agent.take_request())
        (self.bridge / "request.json").symlink_to(self.agent.override)
        self.assertIsNone(self.agent.take_request())
        self.assertTrue(self.agent.override.exists())

    def test_release_check_recovers_after_a_temporary_network_error(self):
        self.agent.status.update(state="failed", phase="checking", message="offline")
        with patch.object(self.agent.github, "latest", return_value=manifest()), \
             patch.object(self.agent, "container", return_value={"Config": {"Labels": {}}}):
            self.agent.check()
        self.assertEqual(self.agent.status["state"], "idle")
        self.assertTrue(self.agent.status["has_update"])

    def test_bridge_only_shares_resource_summary_and_marks_stale_checks(self):
        path = self.agent.state_dir / "disk-status.json"
        atomic_json(path, {"summary": "数据库分区已用 92%", "path": "/private/data"})
        self.agent.publish()
        status = read_json(self.bridge / "status.json")
        self.assertEqual(status["resource_alert"], "数据库分区已用 92%")
        self.assertNotIn("/private/data", json.dumps(status))
        os.utime(path, (1, 1))
        self.assertIn("未更新", self.agent.resource_alert())
        atomic_json(path, {"summary": ""})
        self.assertEqual(self.agent.resource_alert(), "")

    def test_status_is_readable_by_the_application_with_restrictive_host_umask(self):
        previous = os.umask(0o077)
        try:
            self.agent.publish(message="ready")
        finally:
            os.umask(previous)
        self.assertEqual((self.bridge / "status.json").stat().st_mode & 0o777, 0o644)

    def run_update(self, failure=None):
        current = {"Image": "old-id", "Config": {"Labels": {}}, "State": {"Health": {"Status": "healthy"}}}
        current["HostConfig"] = {"LogConfig": {"Type": "json-file", "Config": {}}}
        image = {"Id": "new-id", "Config": {"Labels": {
            "org.opencontainers.image.revision": "b" * 40,
            "org.opencontainers.image.source": "https://github.com/Zzq123746/zzq_GanglAPI",
        }}}
        events = []
        def check():
            with (self.agent.state_dir / "maintenance.lock").open("a") as lock:
                with self.assertRaises(BlockingIOError):
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self.agent.release = manifest()
            self.agent.status["has_update"] = True
        def command(args, **kwargs):
            events.append(args)
            if args[:2] == ["docker", "info"]:
                return b"/var/lib/docker"
            if args[:2] == ["docker", "exec"]:
                return b"1000"
            if args[:3] == ["docker", "image", "inspect"]:
                return json.dumps([image]).encode()
            return b""
        backup = Path(self.temporary.name) / "backup"
        backup.mkdir()
        def backups(operation):
            if failure == "backup":
                raise RuntimeError("backup failed")
            events.append(["backup", operation])
            return backup
        def health(image_id):
            if failure == "health" and image_id == "new-id":
                raise RuntimeError("unhealthy")
            events.append(["healthy", image_id])
        free = 4 * 1024 ** 3
        def usage(path):
            space = 1 if failure == "disk" else free
            if failure == "reserve" and len(events) >= 3:
                space = 2 * 1024 ** 3 + 999
            return type("Usage", (), {"free": space})()
        with patch("agent.shutil.disk_usage", side_effect=usage), \
             patch.object(self.agent, "check", check), patch.object(self.agent, "container", return_value=current), \
             patch.object(self.agent, "command", command), patch.object(self.agent, "backup", backups), \
             patch.object(self.agent, "wait_healthy", health):
            self.agent.update("test-operation")
        return events

    def test_update_backs_up_before_replacing_and_only_recreates_application(self):
        events = self.run_update()
        self.assertEqual(self.agent.status["state"], "succeeded")
        backup_at = next(i for i, event in enumerate(events) if event[0] == "backup")
        up_at = next(i for i, event in enumerate(events) if "--no-deps" in event)
        self.assertLess(backup_at, up_at)
        self.assertEqual(events[up_at][-1], "sub2api")
        self.assertEqual(self.agent.state["sequence"], 2)
        self.assertEqual(read_json(self.agent.override)["services"]["sub2api"]["logging"]["options"]["max-size"], "10m")
        self.assertFalse((self.agent.state_dir / "pending.json").exists())

    def test_small_docker_partition_blocks_download(self):
        events = self.run_update("disk")
        self.assertIn("Docker 分区", self.agent.status["message"])
        self.assertFalse(any("pull" in event for event in events))

    def test_backup_estimate_blocks_shutdown(self):
        events = self.run_update("reserve")
        self.assertIn("备份分区", self.agent.status["message"])
        self.assertFalse(any("stop" in event for event in events))
        self.assertFalse((self.agent.state_dir / "pending.json").exists())

    def test_failed_health_restores_original_image_and_retains_backup(self):
        events = self.run_update("health")
        self.assertEqual(self.agent.status["state"], "failed")
        self.assertEqual(json.loads(self.agent.override.read_text())["services"]["sub2api"]["image"], "old-id")
        self.assertIn(["healthy", "old-id"], events)
        self.assertFalse(self.agent.state_path.exists())
        self.assertTrue((Path(self.temporary.name) / "backup").exists())

    def test_failed_backup_restarts_the_original_application(self):
        self.run_update("backup")
        self.assertEqual(self.agent.status["state"], "failed")
        self.assertEqual(json.loads(self.agent.override.read_text())["services"]["sub2api"]["image"], "old-id")
        self.assertFalse(self.agent.state_path.exists())

    def test_restart_recovers_interrupted_switch(self):
        atomic_json(self.agent.state_dir / "pending.json", {"target": manifest(), "old_image": "old-id",
            "old_override": {"services": {"sub2api": {"image": "old"}}}})
        with patch.object(self.agent, "container", return_value={"Config": {"Labels": {}}, "State": {}}), \
             patch.object(self.agent, "recreate") as recreate, patch.object(self.agent, "wait_healthy") as healthy:
            self.agent.recover_interrupted()
        recreate.assert_called_once()
        healthy.assert_called_once_with("old-id")
        self.assertFalse((self.agent.state_dir / "pending.json").exists())

    def test_watchdog_only_dispatches_missing_upgrade_with_explicit_token(self):
        self.agent.release = manifest()
        latest = {"tag_name": "v0.2.28"}
        recent = {"path": ".github/workflows/gangl-upstream.yml", "head_branch": "main",
                  "created_at": self.agent.status["updated_at"], "status": "completed"}
        empty = {"workflow_runs": []}
        with patch.object(self.agent, "dispatch_token", ""), \
             patch.object(self.agent.github, "get", side_effect=[
                 latest, {"tag_name": "v0.2.27"}, latest, {"workflow_runs": [recent]}, latest, empty, latest
             ]), patch("agent.dispatch_sync") as dispatch:
            self.agent.watchdog()
            self.assertEqual(self.agent.status["watchdog"], "monitoring")
            self.agent.dispatch_token = "private-test"
            self.agent.watchdog()
            self.agent.watchdog()
            dispatch.assert_not_called()
            self.agent.watchdog()
            self.assertEqual(self.agent.status["watchdog"], "triggered")
            self.agent.watchdog()
            dispatch.assert_called_once_with("private-test")
            self.assertNotIn("private-test", (self.bridge / "status.json").read_text())

    def test_restore_copy_requires_confirmation_and_never_replaces_database(self):
        directory = self.agent.state_dir / "backups" / "abc"
        directory.mkdir(parents=True)
        archive = directory / "database.dump"
        archive.write_bytes(b"test")
        atomic_json(directory / "database.json", {"sha256": digest(archive)})
        original = read_json(self.agent.override)
        with patch.object(self.agent, "postgres") as postgres:
            with self.assertRaises(ValueError):
                self.agent.restore_copy("../abc")
            name = self.agent.restore_copy("abc")
            self.assertEqual(postgres.call_count, 2)
            self.assertIn("createdb", postgres.call_args_list[0].args[0])
            self.assertIn("--single-transaction", postgres.call_args.args[0])
            self.assertEqual(postgres.call_args.args[1], name)
            archive.write_bytes(b"tampered")
            with self.assertRaisesRegex(ValueError, "checksum"):
                self.agent.restore_copy("abc")
            self.assertEqual(postgres.call_count, 2)
        with self.assertRaises(ValueError):
            self.agent.activate_copy("abc", "other")
        self.assertEqual(read_json(self.agent.override), original)
        container = {"Image": "old-id", "Config": {"Env": ["DATABASE_DBNAME=" + name]}}
        with patch.object(self.agent, "container", return_value=container), \
             patch.object(self.agent, "recreate") as recreate, \
             patch.object(self.agent, "wait_healthy", side_effect=[RuntimeError("unhealthy"), None, None]):
            with self.assertRaisesRegex(RuntimeError, "unhealthy"):
                self.agent.activate_copy("abc", name)
            self.assertEqual(recreate.call_count, 2)
            self.assertEqual(read_json(self.agent.override), original)
            self.assertFalse((self.agent.state_dir / "activation.json").exists())
            self.agent.activate_copy("abc", name)
            self.assertEqual(read_json(self.agent.override)["services"]["sub2api"]["environment"]["DATABASE_DBNAME"], name)
            self.assertEqual(read_json(directory / "before-activation.json"), original)

    def test_backup_after_recovery_uses_active_database(self):
        override = read_json(self.agent.override)
        override["services"]["sub2api"]["environment"]["DATABASE_DBNAME"] = "gangl_restore_test"
        atomic_json(self.agent.override, override)
        Path(self.config["compose_files"][0]).write_text("services: {}")
        def pg(script, *args, **kwargs):
            if "pg_dump" in script:
                self.assertEqual(args, ("gangl_restore_test",))
                kwargs["stdout"].write(b"dump" * 100)
            else:
                self.assertIn("pg_restore --list", script)
        with patch.object(self.agent, "postgres", pg), patch.object(self.agent, "container", return_value={}):
            backup = self.agent.backup("test")
            self.assertEqual(read_json(backup / "database.json")["sha256"], digest(backup / "database.dump"))

    def test_failed_first_install_still_starts_service_for_retry(self):
        config_path = self.agent.state_dir / "config.json"
        atomic_json(config_path, self.config)
        with patch("install.Updater") as constructor, patch("install.install_units"), patch("install.subprocess.run") as command:
            constructor.return_value.state_dir = self.agent.state_dir
            constructor.return_value.status = {"state": "failed", "message": "Registry unavailable"}
            with self.assertRaisesRegex(SystemExit, "Registry unavailable"):
                enable_service(config_path, True)
        self.assertEqual(command.call_args_list[-1].args[0], ["systemctl", "enable", "--now", "gangl-updater"])


if __name__ == "__main__":
    unittest.main()
