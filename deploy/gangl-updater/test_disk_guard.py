import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from agent import atomic_json
from disk_guard import alert_level, guard, memory_snapshot, prune_docker_logs


class DiskGuardTests(unittest.TestCase):
    def test_thresholds_are_explicit(self):
        self.assertEqual(alert_level(79.9, 80, 90), "normal")
        self.assertEqual(alert_level(80, 80, 90), "warning")
        self.assertEqual(alert_level(90, 80, 90), "critical")

    def test_guard_prunes_and_records_usage_without_touching_database_data(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state = root / "state"
            state.mkdir()
            config = root / "config.json"
            atomic_json(config, {"state_dir": str(state)})
            usage = type("Usage", (), {"total": 1000, "used": 850, "free": 150})()
            with patch("disk_guard.shutil.disk_usage", return_value=usage), \
                    patch("disk_guard.memory_snapshot", return_value={"alert_level": "normal", "available_percent": 50, "swap_used_percent": 0}), \
                    patch("disk_guard.docker_runtime_snapshot", return_value={"available": True, "logs": [], "volumes": []}), \
                    patch("disk_guard.run_prune", return_value={"ok": True, "reclaimed": "16.67GB"}) as prune:
                status = guard(config, directory)
            prune.assert_called_once_with(7)
            self.assertEqual(status["alert_level"], "warning")
            self.assertEqual(status["usage_percent"], 85.0)
            self.assertEqual(json.loads((state / "disk-status.json").read_text())["prune"]["reclaimed"], "16.67GB")
            self.assertFalse((root / "postgres_data").exists())

    def test_guard_skips_prune_while_updater_lock_is_held(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state = root / "state"
            state.mkdir()
            config = root / "config.json"
            atomic_json(config, {"state_dir": str(state)})
            lock = (state / "agent.lock").open("a+")
            import fcntl
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            try:
                usage = type("Usage", (), {"total": 1000, "used": 950, "free": 50})()
                with patch("disk_guard.shutil.disk_usage", return_value=usage), \
                        patch("disk_guard.memory_snapshot", return_value={"alert_level": "normal", "available_percent": 50, "swap_used_percent": 0}), \
                        patch("disk_guard.docker_runtime_snapshot", return_value={"available": True, "logs": [], "volumes": []}), \
                        patch("disk_guard.run_prune") as prune:
                    status = guard(config, directory)
                prune.assert_not_called()
                self.assertTrue(status["prune"]["skipped"])
                self.assertEqual(status["alert_level"], "critical")
            finally:
                fcntl.flock(lock, fcntl.LOCK_UN)
                lock.close()

    def test_memory_snapshot_marks_swap_pressure(self):
        with patch("disk_guard._read_meminfo", return_value={
            "MemTotal": 1000, "MemAvailable": 50, "SwapTotal": 1000, "SwapFree": 100,
        }):
            status = memory_snapshot()
        self.assertEqual(status["alert_level"], "critical")
        self.assertEqual(status["available_percent"], 5.0)
        self.assertEqual(status["swap_used_percent"], 90.0)

    def test_log_pruner_rejects_paths_outside_docker_container_logs(self):
        result = prune_docker_logs([{"path": "/tmp/anything.log", "bytes": 200}], 100)
        self.assertEqual(result["truncated"], 0)
        self.assertEqual(len(result["errors"]), 1)


if __name__ == "__main__":
    unittest.main()
