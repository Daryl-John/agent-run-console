#!/usr/bin/env python3
"""Test stand-in for the claude CLI. Records what it saw, prints a canned stream,
exits non-zero, or sleeps. Used by launch tests."""
import json
import os
import select
import sys
import time

out = os.environ.get("FAKE_CLAUDE_OUT")
if out:
    settings = ""
    argv = sys.argv[1:]
    if "--settings" in argv:
        with open(argv[argv.index("--settings") + 1]) as f:
            settings = f.read()
    r, _, _ = select.select([sys.stdin], [], [], 1)
    stdin_eof = bool(r) and sys.stdin.read() == ""
    with open(out, "a") as f:
        f.write(json.dumps({
            "argv": argv,
            "cwd": os.getcwd(),
            "has_token": "CONSOLE_LAUNCH_TOKEN" in os.environ,
            "has_api_key": "ANTHROPIC_API_KEY" in os.environ,
            "stdin_eof": stdin_eof,
            "settings": settings,
        }) + "\n")
if os.environ.get("FAKE_CLAUDE_SLEEP"):
    time.sleep(60)
stream = os.environ.get("FAKE_CLAUDE_STREAM")
if stream:
    with open(stream) as f:
        sys.stdout.write(f.read())
    sys.stdout.flush()
sys.exit(int(os.environ.get("FAKE_CLAUDE_EXIT", "0")))
