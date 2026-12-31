import datetime as dt
import fcntl
import json
import os
from pathlib import Path
from types import SimpleNamespace
import tempfile
import unittest
from unittest.mock import patch

from agent import atomic_json, digest, read_json
from disk_guard import alert_level, docker_runtime_snapshot, guard, memory_snapshot, run_prune, write_bridge


class DiskGuardTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.state = Path(directory.name)
        self.path = self.state / "config.json"
        self.config = {"state_dir": directory.name, "repository": "example/site",
                       "image_repository": "ghcr.io/example/site", "project": "project",
                       "service": "web", "postgres_container": "project-db"}
        atomic_json(self.path, self.config)
        self.docker = {"available": True, "root": "/docker", "postgres_running": True,
                       "volumes": [{"role": "database", "mountpoint": "/pg", "bytes": 1024}]}
        env = patch.dict(os.environ, {}, clear=True)
        env.start()
        self.addCleanup(env.stop)

    def test_thresholds_are_explicit(self):
        self.assertEqual(alert_level(79.9, 80, 90), "normal")
        self.assertEqual(alert_level(80, 80, 90), "warning")
        self.assertEqual(alert_level(90, 80, 90), "critical")

    def check(self, pg_free=700):
        def usage(path):
            free = pg_free if path == "/pg" else 700
            return SimpleNamespace(total=1000, free=free, used=1000-free)
        with patch("disk_guard.shutil.disk_usage", side_effect=usage), \
             patch("disk_guard._read_meminfo", return_value={"MemTotal": 1000, "MemAvailable": 500}), \
             patch("disk_guard._docker_command", return_value=('{"Type":"Images","Size":"2.5GB"}', "")), \
             patch("disk_guard.docker_runtime_snapshot", return_value=self.docker):
            return guard(self.path)

    def test_idle_agent_does_not_block_cleanup_and_separate_database_can_alert(self):
        with (self.state / "agent.lock").open("a") as lock, \
             patch("disk_guard.run_prune", return_value={"ok": True, "removed": 2}) as prune:
            fcntl.flock(lock, fcntl.LOCK_EX)
            status = self.check(50)
            prune.assert_called_once_with(self.config, 7)
        self.assertEqual(status["alert_level"], "critical")
        self.assertEqual(status["usage_percent"], 30.0)
        self.assertIn("数据库分区已用 95.0%", status["summary"])
        self.assertNotIn("/pg", status["summary"])
        self.assertEqual(status["alerts"], {"database": "critical"})
        self.assertEqual(read_json(self.state / "disk-status.json")["prune"]["removed"], 2)

    def test_update_and_interrupted_recovery_skip_cleanup_but_still_monitor(self):
        with patch("disk_guard.run_prune") as prune:
            with (self.state / "maintenance.lock").open("a") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX)
                status = self.check(100)
                self.assertTrue(status["prune"]["skipped"])
                self.assertEqual(status["alert_level"], "critical")
            for journal in ("pending.json", "activation.json"):
                (self.state / journal).touch()
                self.assertTrue(self.check()["prune"]["skipped"])
                (self.state / journal).unlink()
            prune.assert_not_called()

    def test_bind_and_named_database_mounts_include_wal_and_exclude_secrets(self):
        for kind in ("bind", "volume"):
            data = [{"Name": "/project-db", "State": {"Running": True},
                     "Config": {"Env": ["PGDATA=/pg/18/data", "POSTGRES_PASSWORD=secret"]},
                     "Mounts": [{"Type": kind, "Destination": "/pg", "Source": "/database"},
                                {"Type": kind, "Destination": "/pg/18/data/pg_wal", "Source": "/wal"}]}]
            with patch("disk_guard._docker_command", side_effect=[("/docker", ""), ("project-db", ""),
                                                                 (json.dumps(data), "")]) as command, \
                 patch("disk_guard._path_size", side_effect=[10, 20]):
                result = docker_runtime_snapshot(self.config)
            self.assertIn("label=com.docker.compose.project=project", command.call_args_list[1].args[0])
            self.assertEqual([v["mountpoint"] for v in result["volumes"]], ["/database/18/data", "/wal"])
            self.assertNotIn("secret", json.dumps(result))

    def test_only_old_unreferenced_gangl_images_removed(self):
        repo = self.config["image_repository"]
        images = [{"Id": "sha256:" + str(i) * 64, "RepoDigests": [repo + "@sha256:" + str(i) * 64],
                   "Created": "2025-01-01T00:00:00.123456789Z"} for i in range(7)]
        images[0]["Created"] = dt.datetime.now(dt.timezone.utc).isoformat()
        images[1]["RepoTags"] = ["another/project:v1"]
        images[2]["RepoDigests"] = []
        atomic_json(self.state / "state.json", {"previous_image": images[3]["Id"],
                                                 "image": images[4]["RepoDigests"][0]})
        output = ["\n".join(i["Id"] for i in images), "stopped\n", images[5]["Id"], json.dumps(images), "ok"]
        with patch("disk_guard._docker_command", side_effect=[(text, "") for text in output]) as cmd:
            self.assertEqual(run_prune(self.config, 7)["removed"], 1)
        self.assertIn("label=org.opencontainers.image.source=https://github.com/example/site",
                      cmd.call_args_list[0].args[0])
        self.assertEqual(cmd.call_args_list[-1].args[0], ["image", "rm", "--no-prune", images[6]["Id"]])

    def test_webhook_does_not_repeat_on_every_check_and_reports_recovery(self):
        os.environ["GANGL_DISK_ALERT_WEBHOOK_URL"] = "https://example.invalid"
        with patch("disk_guard.run_prune", return_value={"ok": True}), patch("disk_guard.send_webhook") as send:
            self.check()
            send.assert_not_called()
            for _ in range(4):
                self.check(150)
            self.assertEqual(send.call_count, 1)
            self.check(50)
            self.check()
            self.assertEqual(send.call_count, 3)

    def test_bridge_pressure_recovery_and_last_removal(self):
        self.config["bridge"] = str(self.state)
        atomic_json(self.path, self.config)

        def status(free):
            self.check(free)
            return read_json(self.state / "resources.json")

        with patch("disk_guard.run_prune", return_value={"ok": True, "removed": 1}) as prune:
            first = status(150)
            self.assertEqual(first["protection"], "pelican")
            self.assertNotIn("/pg", json.dumps(first))
            self.assertNotIn("mountpoint", json.dumps(first))
            self.assertEqual(first["disks"][0]["roles"], ["database"])
            self.assertEqual(first["images"], "2.5GB")
            prune.return_value = {"ok": True, "removed": 0}
            self.assertEqual(status(100)["protection"], "paused")
            self.assertEqual(status(250)["protection"], "paused")
            volumes = self.docker["volumes"]
            self.docker["volumes"] = []
            self.assertEqual(status(500)["protection"], "paused")
            self.docker["volumes"] = volumes
            final = status(251)
            self.assertEqual(final["protection"], "normal")
            self.assertEqual(final["last_cleanup"], first["last_cleanup"])
            self.assertEqual(final["cleanup"]["images"], 0)

    def test_missing_wal_mount_blocks_recovery_across_checks(self):
        wal = {"role": "wal", "mountpoint": "/wal", "bytes": 64}
        with patch("disk_guard.run_prune", return_value={"ok": True}):
            self.docker["volumes"].append(wal)
            self.assertEqual(self.check(80)["protection"], "paused")
            self.docker["volumes"].pop()
            for _ in range(2):
                snapshot = self.check()
                self.assertEqual(snapshot["protection"], "paused")
                self.assertIn("wal_unavailable", snapshot["alerts"])
            self.docker["volumes"].append(wal)
            self.assertEqual(self.check()["protection"], "normal")

    def test_failed_report_write_retains_previous_without_temporary_files(self):
        bridge = self.state / "bridge"
        bridge.mkdir()
        (bridge / "resources.json").write_text("previous")
        with patch("disk_guard.public_snapshot", return_value={}), \
             patch("disk_guard.os.replace", side_effect=OSError("disk full")), self.assertRaises(OSError):
            write_bridge(bridge, {})
        self.assertEqual(list(bridge.iterdir()), [bridge / "resources.json"])
        self.assertEqual((bridge / "resources.json").read_text(), "previous")

    def test_backup_rotation_only_verified_sets(self):
        root = self.state / "backups"

        def create(number):
            folder = root / f"aaaa0000-bbbb-cccc-dddd-{number:012d}"
            folder.mkdir(parents=True)
            (folder / "database.dump").write_bytes(b"PGDMP" + bytes(40))
            (folder / "compose-0.yaml").write_bytes(b"project")
            atomic_json(folder / "database.json", {"sha256": digest(folder / "database.dump")})
            atomic_json(folder / "compose-updater.json", {"services": {"web": {}}})
            atomic_json(folder / "completed.json", {f.name: f.stat().st_size for f in folder.iterdir()})
            os.utime(folder, (number, number))
            return folder

        folders = [create(i) for i in range(10)]
        atomic_json(self.state / "state.json", {"backup": str(folders[0])})
        (folders[1] / "completed.json").unlink()
        (folders[1] / "app-data-0.tar").write_bytes(bytes(10240))
        os.utime(folders[1], (1, 1))
        (folders[6] / "database.dump").write_bytes(b"PGDMP" + bytes([1]) * 40)
        (folders[7] / "restored.json").touch()
        (folders[8] / "private").touch()
        (folders[9] / "database.dump").unlink()
        (folders[9] / "database.dump").symlink_to(folders[0] / "database.dump")
        (root / "archive").mkdir()
        (root / "aaaa0000-bbbb-cccc-dddd-000000000010").symlink_to(folders[0])
        with patch("disk_guard.run_prune", return_value={"ok": True}):
            with (self.state / "maintenance.lock").open("a") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX)
                self.assertTrue(self.check()["prune"]["skipped"])
                self.assertTrue(all(f.exists() for f in folders))
            result = self.check()["prune"]["backups"]
        self.assertEqual(result["removed"], 2)
        self.assertEqual([i for i, f in enumerate(folders) if not f.exists()], [1, 2])
        self.assertTrue((root / "archive").exists())
        self.assertTrue((folders[0] / "database.dump").exists())
        (folders[6] / "completed.json").write_text("{}")
        with patch("disk_guard.run_prune", return_value={"ok": True}), patch("disk_guard.digest") as checksum:
            self.assertEqual(self.check()["prune"]["backups"]["removed"], 0)
            checksum.assert_not_called()

    def test_memory_snapshot_marks_swap_pressure(self):
        with patch("disk_guard._read_meminfo", return_value={
            "MemTotal": 1000, "MemAvailable": 500, "SwapTotal": 1000, "SwapFree": 100,
        }):
            status = memory_snapshot()
        self.assertEqual(status["alert_level"], "critical")
        self.assertEqual(status["available_percent"], 50.0)
        self.assertEqual(status["swap_used_percent"], 90.0)
        with patch("disk_guard._read_meminfo", return_value={}):
            self.assertEqual(memory_snapshot()["alert_level"], "warning")


if __name__ == "__main__":
    unittest.main()
