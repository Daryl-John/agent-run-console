#!/usr/bin/env python3
"""Test stand-in for the codex CLI. Records which env vars it saw and exits 0.
Used by launch tests."""
import json
import os

out = os.environ.get("FAKE_CODEX_OUT")
if out:
    names = ["CONSOLE_LAUNCH_TOKEN", "OPENAI_API_KEY", "CODEX_ACCESS_TOKEN", "CODEX_API_KEY", "OPENROUTER_API_KEY"]
    seen = {n: n in os.environ for n in names}
    seen["PATH"] = os.environ.get("PATH")
    seen["HOME"] = os.environ.get("HOME")
    with open(out, "w") as f:
        json.dump(seen, f)
