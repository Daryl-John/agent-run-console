#!/usr/bin/env python3
"""Claude Code PostToolUse hook: posts each tool call to the console.

Claude Code passes the event as JSON on stdin. This script creates one console run
per Claude Code session (cached in a temp file) and appends each tool call as a step.
Tool inputs and outputs are NOT sent unless CONSOLE_LOG_IO=1.

Install: see integrations/claude-code/README.md.
"""

from __future__ import annotations

import json
import os
import re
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
    safe = re.sub(r"[^A-Za-z0-9_-]", "", session)[:128] or "none"
    return os.path.join(tempfile.gettempdir(), f"arc-claude-{safe}.id")


def create_run(cache: str) -> str:
    repo = os.path.basename(git("rev-parse", "--show-toplevel"))
    run = post("/api/runs", {"task": f"Claude Code session in {repo or 'unknown repo'}",
                             "model": "claude-code", "source": "claude_code",
                             "repo": repo, "branch": git("rev-parse", "--abbrev-ref", "HEAD")})
    with open(cache, "w") as f:
        f.write(run["id"])
    return run["id"]


def send(session: str, step: dict) -> None:
    cache = cache_path(session)
    if os.path.exists(cache):
        with open(cache) as f:
            run_id = f.read().strip()
    else:
        run_id = create_run(cache)
    try:
        post(f"/api/runs/{run_id}/events", step)
    except urllib.error.HTTPError as e:
        if e.code != 404:
            raise
        # The console forgot the cached run (e.g. API restart): recreate and retry once.
        post(f"/api/runs/{create_run(cache)}/events", step)


def main() -> None:
    event = json.load(sys.stdin)
    if not isinstance(event, dict):
        return
    session = event.get("session_id")
    step = {"kind": "tool", "name": event.get("tool_name", "unknown"), "latency_ms": 0}
    if LOG_IO:
        step["input"] = event.get("tool_input")
        step["output"] = event.get("tool_response")
    send(session if isinstance(session, str) else "none", step)


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass  # never block Claude Code
    sys.exit(0)
