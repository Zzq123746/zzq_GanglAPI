#!/usr/bin/env python3
"""Prepare an upstream-delta PR without needing all of upstream's Git history."""
import difflib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import urllib.request


def git(*args, **kwargs):
    return subprocess.run(["git", *args], check=True, **kwargs)


def api(method, path, data=None):
    body = json.dumps(data).encode() if data is not None else None
    request = urllib.request.Request("https://api.github.com/" + path, data=body, method=method, headers={
        "Authorization": "Bearer " + os.environ["GH_TOKEN"], "Accept": "application/vnd.github+json",
        "Content-Type": "application/json", "User-Agent": "GanglAPI-Upstream-Sync",
    })
    with urllib.request.urlopen(request, timeout=30) as response:
        content = response.read()
        return json.loads(content) if content else None


GATEWAY = "backend/internal/handler/openai_gateway_handler.go"
PROBE = """\t\tif !observedAccounts[account.ID] {
\t\t\tobservedAccounts[account.ID] = h.overloadProbe.ObserveAttempt(c.Request.Context(), account, forwardModel, forwardStart, result, err)
\t\t}
"""
VIDEO_GUARD = """\t\tif videoSlotErr != nil {
\t\t\th.handleStreamingAwareError(c, http.StatusServiceUnavailable, "server_error", videoSlotErr.Error(), streamStarted)
\t\t\treturn
\t\t}
"""
CONFLICT = re.compile(
    r"^<<<<<<< ours\n(.*?)^\|{7} base\n(.*?)^=======\n(.*?)^>>>>>>> theirs\n", re.M | re.S
)


def expand_adjacent(base, ours, theirs):
    """Reconcile adjacent replacements including expanded blocks, never delete or guess anchors."""
    if not base or max(len(base), len(ours), len(theirs)) > 256 or len(set(base)) != len(base):
        return None
    changes = []
    for side in (ours, theirs):
        for op, i, j, start, end in difflib.SequenceMatcher(None, base, side, autojunk=False).get_opcodes():
            if op == "equal":
                continue
            if op != "replace" or end - start < j - i or set(side[start:end]).intersection(base):
                return None
            changes.append((i, j, side[start:end]))
    cursor, merged = 0, []
    for start, end, block in sorted(changes):
        if start < cursor:
            return None
        merged.extend(base[cursor:start] + block)
        cursor = end
    return "".join(merged + base[cursor:])


def resolve_file(name, text):
    """Resolve only recognized diff3 hunks. Any unknown hunk leaves the file unmerged."""
    def resolve(match):
        ours, base, theirs = match.groups()
        if (name == GATEWAY and not base and ours == PROBE and theirs == VIDEO_GUARD
                and text.count(PROBE) == 1 and text.count(VIDEO_GUARD) == 1
                and text[:match.start()].endswith("return h.gatewayService.Forward(forwardCtx, c, account, attemptBody)\n\t\t}()\n")
                and text[match.end():].startswith("\t\tif h.handleForwardRequestBodyMemoryOverload(")):
            # A rejected local video lease never reached an upstream account.
            return theirs + ours

        # Git flags adjacent replacements even when each side only changed
        # different lines. Require an unambiguous unchanged copy of each line
        # on the other side. Never concatenate competing inserts or deletions.
        original = base.splitlines(keepends=True)
        left = ours.splitlines(keepends=True)
        right = theirs.splitlines(keepends=True)
        if original and len(original) == len(left) == len(right):
            merged = []
            for old, a, b in zip(original, left, right):
                if a != old and b != old and a != b:
                    return match[0]
                merged.append(b if a == old else a)
            return "".join(merged)
        return expand_adjacent(original, left, right) or match[0]

    result, count = CONFLICT.subn(resolve, text)
    if not count or re.search(r"^(?:<{7}|\|{7}|={7}|>{7})(?: |$)", result, re.M):
        return None
    return result


def apply_delta(patch):
    result = subprocess.run(["git", "-c", "merge.conflictStyle=diff3", "apply",
                             "--3way", "--index", str(patch)])
    return resolve_index(result.returncode)


def resolve_index(returncode, merging=False):
    conflicts = subprocess.check_output(
        ["git", "diff", "--name-only", "--diff-filter=U", "-z"], text=True
    ).split("\0")[:-1]
    if not conflicts:
        if returncode:
            raise SystemExit("Could not apply the upstream delta.")
        return [], []
    resolved, pending = [], []
    for name in conflicts:
        path = Path(name)
        merged = None
        if (path.suffix in {".go", ".ts", ".vue", ".js", ".py"} and
                not path.is_symlink() and path.is_file() and path.stat().st_size <= 2_000_000):
            try:
                text = path.read_bytes().decode("utf-8")
                if merging:
                    text = re.sub(r"^<<<<<<< HEAD$", "<<<<<<< ours", text, flags=re.M)
                    text = re.sub(r"^\|{7} [0-9a-f]{7,40}$", "||||||| base", text, flags=re.M)
                    text = re.sub(r"^>>>>>>> [0-9a-f]{7,40}$", ">>>>>>> theirs", text, flags=re.M)
                merged = resolve_file(name, text)
            except UnicodeDecodeError:
                pass
        if merged is None:
            pending.append(name)
        else:
            path.write_bytes(merged.encode("utf-8"))
            git("add", "--", name)
            print("Resolved", name)
            resolved.append(name)
    return pending, resolved


def dispatch(repository, branch):
    api("POST", f"repos/{repository}/actions/workflows/gangl-release.yml/dispatches",
        {"ref": branch, "inputs": {"verify_only": "true"}})


def ensure_verification(repository, branch, sha):
    """Recover from interrupted dispatch, and retry a failed verification once."""
    path = f"repos/{repository}/actions/workflows/gangl-release.yml/runs"
    runs = api("GET", f"{path}?head_sha={sha}&event=workflow_dispatch")["workflow_runs"]
    runs = [run for run in runs if run["head_branch"] == branch and run["head_sha"] == sha]
    if not runs:
        dispatch(repository, branch)
    else:
        retry_once(repository, runs)


def retry_once(repository, runs):
    if len(runs) == 1 and runs[0]["conclusion"] in ("failure", "timed_out") and runs[0]["run_attempt"] == 1:
        api("POST", f"repos/{repository}/actions/runs/{runs[0]['id']}/rerun-failed-jobs")


def ensure_publication(repository, tag):
    """Recover a missed dispatch or a transient failure after the upgrade landed."""
    published = api("GET", f"repos/{repository}/releases/latest")["tag_name"]
    match = re.fullmatch(r"gangl-v(\d+)\.(\d+)\.(\d+)-r\d+", published)
    if not match or tuple(map(int, match.groups())) >= tuple(map(int, tag[1:].split("."))):
        return
    sha = git_text("rev-parse", "HEAD")
    if (Path("backend/cmd/server/VERSION").read_text().strip() != tag[1:]
            or api("GET", f"repos/{repository}/git/ref/heads/main")["object"]["sha"] != sha):
        return
    path = f"repos/{repository}/actions/workflows/gangl-release.yml/runs"
    runs = api("GET", f"{path}?head_sha={sha}&branch=main")["workflow_runs"]
    runs = [run for run in runs if run["head_branch"] == "main" and run["head_sha"] == sha
            and run["event"] in ("push", "workflow_dispatch")]
    if runs:
        retry_once(repository, runs)
        return
    # Give merge-upstream time to dispatch its own run and GitHub time to index it.
    if time.time() - int(git_text("log", "-1", "--format=%ct")) < 180:
        return
    prs = api("GET", f"repos/{repository}/commits/{sha}/pulls")
    if any(pr["merged_at"] and pr["merge_commit_sha"] == sha and pr["base"]["ref"] == "main"
           and pr["head"]["ref"] == f"upstream/{tag}" and pr["user"]["login"] == "github-actions[bot]"
           for pr in prs):
        api("POST", f"repos/{repository}/actions/workflows/gangl-release.yml/dispatches",
            {"ref": "main", "inputs": {"verify_only": "false"}})


def bot_branch(repository, pr):
    return (pr["state"] == "open" and pr["base"]["ref"] == "main"
            and (pr["head"]["repo"] or {}).get("full_name") == repository
            and pr["user"]["login"] == "github-actions[bot]")


def git_text(*args):
    return subprocess.check_output(["git", *args], text=True).strip()


def mark_ready(repository, pr, title, message):
    api("PATCH", f"repos/{repository}/pulls/{pr['number']}", {"title": title, "body": message})
    result = api("POST", "graphql", {
        "query": "mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }",
        "variables": {"id": pr["node_id"]},
    })
    if result.get("errors") or result["data"]["markPullRequestReadyForReview"]["pullRequest"]["isDraft"]:
        raise SystemExit(f"Could not mark upgrade ready: {pr['html_url']}")


def configure_bot():
    git("config", "user.name", "github-actions[bot]")
    git("config", "user.email", "41898282+github-actions[bot]@users.noreply.github.com")


def refresh_upgrade(branch, previous, title):
    # Only advance the bot branch by a regular merge. A competing push is
    # rejected by Git and no approval or verification travels to the new SHA.
    if subprocess.run(["git", "merge-base", "--is-ancestor", "HEAD", previous]).returncode == 0:
        return previous
    configure_bot()
    main_sha = git_text("rev-parse", "HEAD")
    git("switch", "--detach", previous)
    result = subprocess.run(["git", "-c", "merge.conflictStyle=diff3", "merge", "--no-commit", "--no-ff", main_sha])
    if result.returncode:
        conflicts, _ = resolve_index(result.returncode, merging=True)
        if conflicts:
            raise SystemExit("Cannot merge updated main safely. Review the upgrade PR. " + ", ".join(conflicts))
    git("commit", "-m", title)
    git("push", "origin", f"HEAD:refs/heads/{branch}")
    return git_text("rev-parse", "HEAD")


def main():
    config_path = Path(".github/gangl/upstream.json")
    baseline = json.loads(config_path.read_text())
    release = api("GET", f"repos/{baseline['repository']}/releases/latest")
    tag = release["tag_name"]
    if not re.fullmatch(r"v\d+\.\d+\.\d+", tag) or release.get("draft") or release.get("prerelease"):
        raise SystemExit("Upstream release is not a stable version.")
    current = tuple(map(int, baseline["tag"].lstrip("v").split(".")))
    latest = tuple(map(int, tag[1:].split(".")))
    repository = os.environ["GITHUB_REPOSITORY"]
    if latest <= current:
        if latest == current:
            ensure_publication(repository, tag)
        print("Already synchronized:", tag)
        return

    owner = repository.split("/")[0]
    branch = "upstream/" + tag
    destination = Path(".github/gangl") / (tag + ".patch")
    existing = api("GET", f"repos/{repository}/pulls?state=all&head={owner}:{branch}")
    pr = existing[0] if existing else None
    previous = None
    title = "升级 GanglAPI 到官方 " + tag
    message = "合并官方 " + tag + " 的功能与修复。\n\n官方发布说明：" + release["html_url"] + "\n\n"
    message += "保留 GanglAPI 发布工作流。验证通过后自动合并并发布可在网页安装的镜像。\n"
    if pr:
        if not bot_branch(repository, pr):
            print("Leaving existing PR unchanged:", pr["html_url"])
            return
        previous = pr["head"]["sha"]
        git("fetch", "--no-tags", "origin", f"refs/heads/{branch}")
        if git_text("rev-parse", "FETCH_HEAD") != previous:
            raise SystemExit("Branch moved while checking upgrade PR.")
        if git_text("log", "-1", "--format=%ae", previous) != "41898282+github-actions[bot]@users.noreply.github.com":
            print("Preserving manual resolution:", pr["html_url"])
            return
        if git_text("log", "-1", "--format=%s", previous) == title:
            previous = refresh_upgrade(branch, previous, title)
            if pr["draft"]:
                mark_ready(repository, pr, title, message)
            ensure_verification(repository, branch, previous)
            return
        if (not pr["draft"] or git_text("log", "-1", "--format=%s", previous) != "处理官方 " + tag + " 升级冲突"
                or git_text("diff", "--name-only", previous + "^", previous) != str(destination)):
            print("Leaving edited upgrade unchanged:", pr["html_url"])
            return
        git("merge-base", "--is-ancestor", previous + "^", "HEAD")
        if git_text("rev-parse", previous + "^") == git_text("rev-parse", "HEAD") and os.getenv("GITHUB_EVENT_NAME") == "schedule":
            print("Unresolved conflicts, waiting for an updated main:", pr["html_url"])
            return

    configure_bot()
    git("fetch", "--depth=1", "--no-tags", "https://github.com/" + baseline["repository"] + ".git",
        "tag", baseline["tag"], "tag", tag)
    base = git_text("rev-parse", baseline["tag"] + "^{}")
    if base != baseline["commit"]:
        raise SystemExit("Stored upstream baseline changed. Resolve it before syncing.")
    target = git_text("rev-parse", tag + "^{}")
    git("switch", "-c", branch)
    with tempfile.TemporaryDirectory() as temporary:
        patch = Path(temporary) / "upstream.patch"
        with patch.open("wb") as out:
            git("diff", "--binary", "--full-index", base, target, "--", ".",
                ":(exclude)backend/cmd/server/VERSION", ":(exclude).github/workflows/**",
                ":(exclude).github/gangl/**", stdout=out)
        if previous:
            if subprocess.check_output(["git", "show", f"{previous}:{destination}"]) != patch.read_bytes():
                raise SystemExit("Draft patch differs from the upstream release.")
            # Preserve the bot's draft in history without carrying its patch
            # file into the product or force-pushing the branch.
            git("merge", "--no-ff", "--no-commit", previous)
            git("restore", "--source=HEAD", "--staged", "--worktree", "--", str(destination))
        conflicts, resolved = apply_delta(patch) if patch.stat().st_size else ([], [])
        if conflicts:
            print("::warning::Unresolved upgrade conflicts:", ", ".join(conflicts))
            if previous:
                print("Keeping original draft:", pr["html_url"])
                return
            # Discard only the attempted delta in the disposable CI checkout.
            git("restore", "--source=HEAD", "--staged", "--worktree", "--", ".")
            destination.write_bytes(patch.read_bytes())
            message = "## 需要处理合并冲突\n\n上游版本 " + tag + " 与当前定制代码存在冲突。完整补丁已附在分支中。\n\n"
            message += "\n".join("- " + name for name in conflicts)
            message += "\n\n更新 main 上的合并规则可自动重试。手动处理时请更新版本文件和 .github/gangl/upstream.json 并验证。"
            title = "处理官方 " + tag + " 升级冲突"
            git("add", str(destination))
        else:
            if resolved:
                message += "\n已自动解决的冲突\n" + "\n".join("- " + name for name in resolved)
            Path("backend/cmd/server/VERSION").write_text(tag[1:] + "\n")
            config_path.write_text(json.dumps({**baseline, "tag": tag, "commit": target}, indent=2) + "\n")
            git("add", "backend/cmd/server/VERSION", str(config_path))
        git("commit", "-m", title)
        git("push", "--set-upstream", "origin", branch)
        if previous:
            mark_ready(repository, pr, title, message)
        else:
            pr = api("POST", f"repos/{repository}/pulls", {"title": title, "head": branch, "base": "main", "body": message, "draft": bool(conflicts)})
        print(pr["html_url"])
        if not conflicts:
            dispatch(repository, branch)


if __name__ == "__main__":
    main()
