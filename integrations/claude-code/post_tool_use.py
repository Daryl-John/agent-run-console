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
import subprocess
import sys
import tempfile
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


def run_id_for(session: str) -> str:
    cache = os.path.join(tempfile.gettempdir(), f"arc-claude-{session}.id")
    if os.path.exists(cache):
        return open(cache).read().strip()
    repo = os.path.basename(git("rev-parse", "--show-toplevel"))
    run = post("/api/runs", {"task": f"Claude Code session in {repo or 'unknown repo'}",
                             "model": "claude-code", "source": "claude_code",
                             "repo": repo, "branch": git("rev-parse", "--abbrev-ref", "HEAD")})
    with open(cache, "w") as f:
        f.write(run["id"])
    return run["id"]


def main() -> None:
    event = json.load(sys.stdin)
    step = {"kind": "tool", "name": event.get("tool_name", "unknown"), "latency_ms": 0}
    if LOG_IO:
        step["input"] = event.get("tool_input")
        step["output"] = event.get("tool_response")
    try:
        post(f"/api/runs/{run_id_for(event.get('session_id', 'none'))}/events", step)
    except Exception:
        pass  # never block Claude Code if the console is down


if __name__ == "__main__":
    main()
