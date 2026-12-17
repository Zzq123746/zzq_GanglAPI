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

    def test_recognized_gateway_conflict_checks_video_before_account(self):
        before = "\t\t\treturn h.gatewayService.Forward(forwardCtx, c, account, attemptBody)\n\t\t}()\n"
        after = "\t\tif h.handleForwardRequestBodyMemoryOverload(c, err, streamStarted) {\n"
        text = before + "<<<<<<< ours\n" + sync.PROBE + "||||||| base\n=======\n" + sync.VIDEO_GUARD + ">>>>>>> theirs\n" + after
        self.assertEqual(sync.resolve_file(sync.GATEWAY, text), before + sync.VIDEO_GUARD + sync.PROBE + after)
        self.assertIsNone(sync.resolve_file("other.go", text))
        self.assertIsNone(sync.resolve_file(sync.GATEWAY, text.replace("videoSlotErr", "otherErr")))

    def test_resolves_only_disjoint_changes_and_never_drops_unknown_hunks(self):
        text = "<<<<<<< ours\nA\nb\n||||||| base\na\nb\n=======\na\nB\n>>>>>>> theirs\n"
        self.assertEqual(sync.resolve_file("feature.go", text), "A\nB\n")
        disputed = text.replace("a\nB", "X\nB")
        self.assertIsNone(sync.resolve_file("feature.go", text + disputed))
        self.assertIsNone(sync.resolve_file("feature.go", text.replace("\nA\n", "\n")))

    def test_expanded_replacements_keep_both_sides_without_guessing(self):
        text = "<<<<<<< ours\nA1\nA2\nb\n||||||| base\na\nb\n=======\na\nB\n>>>>>>> theirs\n"
        self.assertEqual(sync.resolve_file("feature.go", text), "A1\nA2\nB\n")
        for unsafe in [text.replace("a\nB", "X\nB"), text.replace("A1", "a"), text.replace("a\nb", "a\na")]:
            self.assertIsNone(sync.resolve_file("feature.go", unsafe))

    def test_merge_from_advancing_main_resolves_disjoint_hunks(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            git(root, "init", "-b", "main")
            git(root, "config", "user.name", "Test")
            git(root, "config", "user.email", "test@example.com")
            file = root / "feature.go"
            file.write_text("a\nb\n")
            git(root, "add", ".")
            git(root, "commit", "-m", "base")
            git(root, "switch", "-c", "upgrade")
            file.write_text("A\nb\n")
            git(root, "commit", "-am", "upgrade")
            git(root, "switch", "main")
            file.write_text("a\nB\n")
            git(root, "commit", "-am", "custom")
            advanced = git(root, "rev-parse", "HEAD")
            git(root, "switch", "upgrade")
            previous = os.getcwd()
            try:
                os.chdir(root)
                result = subprocess.run(["git", "-c", "merge.conflictStyle=diff3", "merge", "--no-commit", advanced])
                self.assertEqual(result.returncode, 1)
                self.assertEqual(sync.resolve_index(1, merging=True), ([], ["feature.go"]))
                self.assertEqual(file.read_text(), "A\nB\n")
            finally:
                os.chdir(previous)

    def test_only_open_bot_branches_in_the_same_repo_are_managed(self):
        pr = dict(base={"ref": "main"}, state="open", head={"repo": {"full_name": "owner/app"}},
                  user={"login": "github-actions[bot]"})
        self.assertTrue(sync.bot_branch("owner/app", pr))
        for changes in ({"state": "closed"}, {"head": {"repo": None}}, {"user": {"login": "developer"}},
                        {"head": {"repo": {"full_name": "fork/app"}}}, {"base": {"ref": "other"}}):
            self.assertFalse(sync.bot_branch("owner/app", {**pr, **changes}))

    def test_resume_verification_scopes_runs_and_retries_only_once(self):
        branch = "upstream/v1.2.4"
        run = {"id": 8, "head_branch": branch, "head_sha": "abc", "run_attempt": 1, "conclusion": "failure"}
        for changes, expected in [({}, "rerun-failed-jobs"), ({"run_attempt": 2}, None),
                                  ({"conclusion": None}, None), ({"conclusion": "success"}, None),
                                  ({"conclusion": "cancelled"}, None), ({"head_sha": "old"}, "dispatches")]:
            with self.subTest(changes=changes), patch.object(sync, "api", return_value={"workflow_runs": [{**run, **changes}]}) as api:
                sync.ensure_verification("owner/repo", branch, "abc")
                self.assertEqual(api.call_count, 2 if expected else 1)
                if expected:
                    self.assertEqual(api.call_args.args[0], "POST")
                    self.assertTrue(api.call_args.args[1].endswith(expected))

    def test_recover_bot_draft_without_replacing_the_branch(self):
        self.scenario(True, resume=True)

    def test_missing_publication_requires_a_merged_bot_upgrade_and_no_running_job(self):
        pr = dict(merged_at="2026-12-17", merge_commit_sha="abc", base={"ref": "main"},
                  head={"ref": "upstream/v1.2.4"}, user={"login": "github-actions[bot]"})
        run = dict(id=4, head_branch="main", head_sha="abc", event="workflow_dispatch",
                   run_attempt=1, conclusion=None)
        for changes, runs, expected in [
            ({}, [], "dispatches"),
            ({"merged_at": None}, [], None),
            ({"merge_commit_sha": "old"}, [], None),
            ({"user": {"login": "human"}}, [], None),
            ({}, [run], None),
            ({}, [{**run, "conclusion": "failure"}], "rerun-failed-jobs"),
            ({}, [{**run, "conclusion": "failure", "run_attempt": 2}], None),
        ]:
            posts = []

            def request(method, path, data=None):
                if method == "POST":
                    posts.append((path.split("/")[-1], data))
                    return
                if path.endswith("releases/latest"):
                    return {"tag_name": "gangl-v1.2.3-r22"}
                if path.endswith("/heads/main"):
                    return {"object": {"sha": "abc"}}
                if path.endswith("/pulls"):
                    return [{**pr, **changes}]
                self.assertIn("head_sha=abc&branch=main", path)
                return {"workflow_runs": runs}

            with self.subTest(changes=changes, runs=runs), patch.object(sync, "api", request), \
                    patch.object(sync, "git_text", side_effect=["abc", "0"]), \
                    patch.object(Path, "read_text", return_value="1.2.4\n"):
                sync.ensure_publication("owner/project", "v1.2.4")
                self.assertEqual([p[0] for p in posts], [expected] if expected else [])
                if expected == "dispatches":
                    self.assertEqual(posts[0][1], {"ref": "main", "inputs": {"verify_only": "false"}})

    def test_published_version_does_not_dispatch_again(self):
        for tag in ("gangl-v1.2.4-r23", "gangl-v1.2.5-r25"):
            with patch.object(sync, "api", return_value={"tag_name": tag}) as api:
                sync.ensure_publication("owner/project", "v1.2.4")
                api.assert_called_once_with("GET", "repos/owner/project/releases/latest")

    def scenario(self, conflict, resume=False):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            upstream = root / "upstream"
            upstream.mkdir()
            git(upstream, "init", "-b", "main")
            git(upstream, "config", "user.name", "Test")
            git(upstream, "config", "user.email", "test@example.com")
            (upstream / "backend/cmd/server").mkdir(parents=True)
            (upstream / "backend/cmd/server/VERSION").write_text("1.2.3\n")
            feature = "feature.go" if resume else "feature.txt"
            (upstream / feature).write_text("a\nb\n" if resume else "before\n")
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
                (local / feature).write_text("A\nb\n" if resume else "custom behavior\n")
            git(local, "add", ".")
            git(local, "commit", "-m", "custom")
            (upstream / feature).write_text("a\nB\n" if resume else "upstream improvement\n")
            (upstream / ".github/workflows/release.yml").write_text("new upstream workflow\n")
            git(upstream, "add", ".")
            git(upstream, "commit", "-m", "release")
            git(upstream, "tag", "v1.2.4")
            calls = []
            previous_prs = []
            def api(method, path, data=None):
                calls.append((method, path, data))
                if path.endswith("releases/latest"):
                    return {"tag_name": "v1.2.4", "html_url": "https://github.com/Wei-Shaw/sub2api/releases/tag/v1.2.4"}
                if path == "graphql":
                    return {"data": {"markPullRequestReadyForReview": {"pullRequest": {"isDraft": False}}}}
                if method == "GET":
                    return previous_prs
                return {"html_url": "https://github.com/owner/repo/pull/1"}
            actual_git = sync.git
            def run_git(*args, **kwargs):
                args = [str(upstream) if item == "https://github.com/Wei-Shaw/sub2api.git" else item for item in args]
                return actual_git(*args, **kwargs)
            previous = os.getcwd()
            try:
                os.chdir(local)
                with patch.object(sync, "api", api), patch.object(sync, "git", run_git), patch.dict(os.environ, {"GITHUB_REPOSITORY": "owner/repo"}):
                    if not resume:
                        sync.main()
                    else:
                        with patch.object(sync, "resolve_file", return_value=None):
                            sync.main()
                        old = git(local, "rev-parse", "HEAD")
                        previous_prs.append({
                            "state": "open", "number": 4, "draft": True, "node_id": "pr4", "html_url": "draft",
                            "base": {"ref": "main"}, "user": {"login": "github-actions[bot]"},
                            "head": {"sha": old, "repo": {"full_name": "owner/repo"}},
                        })
                        git(local, "switch", "main")
                        git(local, "branch", "-m", "upstream/v1.2.4", "old-draft")
                        git(local, "commit", "--allow-empty", "-m", "new rule")
                        sync.main()
                        git(local, "merge-base", "--is-ancestor", old, "HEAD")
                        self.assertEqual((local / feature).read_text(), "A\nB\n")
                        self.assertFalse((local / ".github/gangl/v1.2.4.patch").exists())
                        self.assertTrue(any(path == "graphql" for _, path, _ in calls))
                        self.assertTrue(any(path.endswith("dispatches") for _, path, _ in calls))
                        verified = git(local, "rev-parse", "HEAD")
                        git(local, "switch", "main")
                        (local / "custom.txt").write_text("new customization\n")
                        git(local, "commit", "-am", "another update")
                        advanced = git(local, "rev-parse", "HEAD")
                        refreshed = sync.refresh_upgrade("upstream/v1.2.4", verified, "upgrade")
                        for parent in (advanced, verified):
                            git(local, "merge-base", "--is-ancestor", parent, refreshed)
                        self.assertEqual((local / "custom.txt").read_text(), "new customization\n")
                        self.assertEqual((local / feature).read_text(), "A\nB\n")
                        self.assertEqual(git(remote, "rev-parse", "refs/heads/upstream/v1.2.4"), refreshed)
                        self.assertEqual(sum(path.endswith("/pulls") for _, path, _ in calls), 1)
                        return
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
