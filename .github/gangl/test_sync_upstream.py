import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("sync_upstream", Path(__file__).with_name("sync_upstream.py"))
sync = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sync)


def git(root, *args):
    return subprocess.check_output(["git", "-C", str(root), *args], stderr=subprocess.DEVNULL, text=True).strip()


class SyncTests(unittest.TestCase):
    def test_workflow_dispatch_accepts_empty_success_response(self):
        with patch.dict(os.environ, {"GH_TOKEN": "test-token"}), \
             patch.object(sync.urllib.request, "urlopen", return_value=io.BytesIO(b"")):
            self.assertIsNone(sync.api("POST", "repos/owner/repo/actions/workflows/release/dispatches", {"ref": "main"}))

    def scenario(self, conflict):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            upstream = root / "upstream"
            upstream.mkdir()
            git(upstream, "init", "-b", "main")
            git(upstream, "config", "user.name", "Test")
            git(upstream, "config", "user.email", "test@example.com")
            (upstream / "backend/cmd/server").mkdir(parents=True)
            (upstream / "backend/cmd/server/VERSION").write_text("1.2.3\n")
            (upstream / "feature.txt").write_text("before\n")
            (upstream / ".github/workflows").mkdir(parents=True)
            (upstream / ".github/workflows/release.yml").write_text("original workflow\n")
            git(upstream, "add", ".")
            git(upstream, "commit", "-m", "baseline")
            base = git(upstream, "rev-parse", "HEAD")
            git(upstream, "tag", "v1.2.3")
            local = root / "local"
            git(root, "clone", str(upstream), str(local))
            git(local, "config", "user.name", "Test")
            git(local, "config", "user.email", "test@example.com")
            remote = root / "remote.git"
            git(root, "init", "--bare", str(remote))
            git(local, "remote", "set-url", "origin", str(remote))
            (local / ".github/gangl").mkdir()
            (local / ".github/gangl/upstream.json").write_text(json.dumps({"repository": "Wei-Shaw/sub2api", "tag": "v1.2.3", "commit": base}))
            (local / "custom.txt").write_text("GanglAPI customization\n")
            if conflict:
                (local / "feature.txt").write_text("custom behavior\n")
            git(local, "add", ".")
            git(local, "commit", "-m", "custom")
            (upstream / "feature.txt").write_text("upstream improvement\n")
            (upstream / ".github/workflows/release.yml").write_text("new upstream workflow\n")
            git(upstream, "add", ".")
            git(upstream, "commit", "-m", "release")
            git(upstream, "tag", "v1.2.4")
            calls = []
            def api(method, path, data=None):
                calls.append((method, path, data))
                if path.endswith("releases/latest"):
                    return {"tag_name": "v1.2.4", "html_url": "https://github.com/Wei-Shaw/sub2api/releases/tag/v1.2.4"}
                if method == "GET":
                    return []
                return {"html_url": "https://github.com/owner/repo/pull/1"}
            actual_git = sync.git
            def run_git(*args, **kwargs):
                args = [str(upstream) if item == "https://github.com/Wei-Shaw/sub2api.git" else item for item in args]
                return actual_git(*args, **kwargs)
            previous = os.getcwd()
            try:
                os.chdir(local)
                with patch.object(sync, "api", api), patch.object(sync, "git", run_git), patch.dict(os.environ, {"GITHUB_REPOSITORY": "owner/repo"}):
                    sync.main()
            finally:
                os.chdir(previous)
            self.assertEqual((local / "custom.txt").read_text(), "GanglAPI customization\n")
            self.assertEqual((local / ".github/workflows/release.yml").read_text(), "original workflow\n")
            pr = next(data for method, path, data in calls if method == "POST" and path.endswith("/pulls"))
            self.assertEqual(pr["draft"], conflict)
            if conflict:
                self.assertEqual((local / "feature.txt").read_text(), "custom behavior\n")
                self.assertTrue((local / ".github/gangl/v1.2.4.patch").exists())
            else:
                self.assertEqual((local / "feature.txt").read_text(), "upstream improvement\n")
                self.assertEqual((local / "backend/cmd/server/VERSION").read_text(), "1.2.4\n")
                self.assertTrue(any("dispatches" in path for _, path, _ in calls))

    def test_clean_delta_keeps_customizations_and_runs_verification(self):
        self.scenario(False)

    def test_conflicting_delta_is_a_draft_with_original_code_and_patch(self):
        self.scenario(True)


if __name__ == "__main__":
    unittest.main()
