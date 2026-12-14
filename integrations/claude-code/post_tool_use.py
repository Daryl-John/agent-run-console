#!/usr/bin/env python3
"""Claude Code PostToolUse hook: posts each tool call to the console.

Claude Code passes the event as JSON on stdin. This script creates one console run
per Claude Code session (cached in a private 0700 per-user dir under the temp dir) and appends each tool call as a step.
Tool inputs and outputs are NOT sent unless CONSOLE_LOG_IO=1. Then they are redacted and truncated
by redact.py first (best-effort); raw values are never sent.

Install: see integrations/claude-code/README.md.
"""

from __future__ import annotations

import json
import os
import re
import stat
import subprocess
import sys
import tempfile
import urllib.error
import urllib.request

API = os.environ.get("CONSOLE_API", "http://localhost:8080")
LOG_IO = os.environ.get("CONSOLE_LOG_IO") == "1"


def post(path: str, body: dict) -> dict:
    req = urllib.request.Request(f"{API}{path}", data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"}, method="POST")
    with urllib.request.urlopen(req, timeout=5) as res:
        return json.loads(res.read())


def git(*args: str) -> str:
    try:
        return subprocess.run(["git", *args], capture_output=True, text=True, timeout=2).stdout.strip()
    except Exception:
        return ""


def cache_path(session: str) -> str:
    """Cache file in a private per-user dir (0700, owned by us, never a symlink) under the temp dir."""
    safe = re.sub(r"[^A-Za-z0-9_-]", "", session)[:128] or "none"
    d = os.path.join(tempfile.gettempdir(), f"arc-claude-{os.getuid()}")
    try:
        os.mkdir(d, 0o700)
    except FileExistsError:
        pass
    st = os.lstat(d)
    if not stat.S_ISDIR(st.st_mode) or st.st_uid != os.getuid() or st.st_mode & 0o077:
        raise OSError("unsafe cache directory")
    return os.path.join(d, f"{safe}.id")


def read_cache(cache: str) -> str:
    try:
        fd = os.open(cache, os.O_RDONLY | os.O_NOFOLLOW)
    except OSError:
        return ""  # missing, or a symlink: treated as no cache and replaced on write
    with os.fdopen(fd) as f:
        return f.read(256).strip()


def write_cache(cache: str, run_id: str) -> None:
    tmp = f"{cache}.{os.getpid()}.tmp"
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    try:
        with os.fdopen(fd, "w") as f:
            f.write(run_id)
        os.replace(tmp, cache)  # replaces a symlink at the cache path, never writes through it
    except BaseException:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


def create_run(cache: str) -> str:
    repo = os.path.basename(git("rev-parse", "--show-toplevel"))
    run = post("/api/runs", {"task": f"Claude Code session in {repo or 'unknown repo'}",
                             "model": "claude-code", "source": "claude_code",
                             "repo": repo, "branch": git("rev-parse", "--abbrev-ref", "HEAD")})
    write_cache(cache, run["id"])
    return run["id"]


def session_key(event: object) -> str | None:
    """The session id from a hook event, or None when the event is not a JSON object."""
    if not isinstance(event, dict):
        return None
    session = event.get("session_id")
    return session if isinstance(session, str) else "none"


def send(session: str, step: dict) -> None:
    cache = cache_path(session)
    run_id = read_cache(cache) or create_run(cache)
    try:
        post(f"/api/runs/{run_id}/events", step)
    except urllib.error.HTTPError as e:
        if e.code != 404:
            raise
        # The console forgot the cached run (e.g. API restart): recreate and retry once.
        post(f"/api/runs/{create_run(cache)}/events", step)


def main() -> None:
    event = json.load(sys.stdin)
    session = session_key(event)
    if session is None:
        return
    step = {"kind": "tool", "name": event.get("tool_name", "unknown"), "latency_ms": 0}
    if LOG_IO:
        import redact  # inside main() so a missing module takes the never-block path

        step["input"], step["output"] = redact.prepare(event.get("tool_input"), event.get("tool_response"))
    send(session, step)


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass  # never block Claude Code
    sys.exit(0)
