#!/usr/bin/env python3
"""Prepare an upstream-delta PR without needing all of upstream's Git history."""
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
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


def main():
    config_path = Path(".github/gangl/upstream.json")
    baseline = json.loads(config_path.read_text())
    release = api("GET", f"repos/{baseline['repository']}/releases/latest")
    tag = release["tag_name"]
    if not re.fullmatch(r"v\d+\.\d+\.\d+", tag) or release.get("draft") or release.get("prerelease"):
        raise SystemExit("Upstream release is not a stable version.")
    current = tuple(map(int, baseline["tag"].lstrip("v").split(".")))
    latest = tuple(map(int, tag[1:].split(".")))
    if latest <= current:
        print("Already synchronized:", tag)
        return
    repository = os.environ["GITHUB_REPOSITORY"]
    owner = repository.split("/")[0]
    branch = "upstream/" + tag
    existing = api("GET", f"repos/{repository}/pulls?state=all&head={owner}:{branch}")
    if existing:
        print("An upgrade pull request already exists:", existing[0]["html_url"])
        return
    git("config", "user.name", "github-actions[bot]")
    git("config", "user.email", "41898282+github-actions[bot]@users.noreply.github.com")
    git("fetch", "--depth=1", "--no-tags", "https://github.com/" + baseline["repository"] + ".git",
        "tag", baseline["tag"], "tag", tag)
    base = subprocess.check_output(["git", "rev-parse", baseline["tag"] + "^{}"], text=True).strip()
    if base != baseline["commit"]:
        raise SystemExit("Stored upstream baseline changed. Resolve it before syncing.")
    target = subprocess.check_output(["git", "rev-parse", tag + "^{}"], text=True).strip()
    git("switch", "-c", branch)
    with tempfile.TemporaryDirectory() as temporary:
        patch = Path(temporary) / "upstream.patch"
        with patch.open("wb") as out:
            git("diff", "--binary", "--full-index", baseline["tag"], tag, "--", ".",
                ":(exclude)backend/cmd/server/VERSION", ":(exclude).github/workflows/**",
                ":(exclude).github/gangl/**", stdout=out)
        result = subprocess.run(["git", "apply", "--3way", "--index", str(patch)])
        conflicts = subprocess.check_output(["git", "diff", "--name-only", "--diff-filter=U"], text=True).splitlines()
        if result.returncode and not conflicts:
            raise SystemExit("Could not apply the upstream delta.")
        if conflicts:
            # Disposable CI checkout; keep the delta without invalid source.
            git("reset", "--hard", "HEAD")
            destination = Path(".github/gangl") / (tag + ".patch")
            destination.write_bytes(patch.read_bytes())
            message = "## 需要处理合并冲突\n\n上游版本 " + tag + " 与当前定制代码存在冲突。完整补丁已附在分支中。\n\n"
            message += "\n".join("- " + name for name in conflicts)
            message += "\n\n处理完冲突后，更新 .github/gangl/upstream.json 的 tag/commit 和版本文件，运行测试再将此 PR 标为 ready。\n"
            title = "处理官方 " + tag + " 升级冲突"
            git("add", str(destination))
        else:
            Path("backend/cmd/server/VERSION").write_text(tag[1:] + "\n")
            config_path.write_text(json.dumps({**baseline, "tag": tag, "commit": target}, indent=2) + "\n")
            git("add", "backend/cmd/server/VERSION", str(config_path))
            message = "合并官方 " + tag + " 的功能与修复。\n\n官方发布说明：" + release["html_url"] + "\n\n"
            message += "本 PR 自动合并业务源码，保留 GanglAPI 发布工作流。合并后构建并发布可在网页安装的镜像。\n"
            title = "升级 GanglAPI 到官方 " + tag
        git("commit", "-m", title)
        git("push", "--set-upstream", "origin", branch)
        pr = api("POST", f"repos/{repository}/pulls", {"title": title, "head": branch, "base": "main", "body": message, "draft": bool(conflicts)})
        print(pr["html_url"])
        if not conflicts:
            # Token-created PRs do not trigger pull_request workflows.
            api("POST", f"repos/{repository}/actions/workflows/gangl-release.yml/dispatches",
                {"ref": branch, "inputs": {"verify_only": "true"}})


if __name__ == "__main__":
    main()
