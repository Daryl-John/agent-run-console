#!/usr/bin/env python3
"""Claude Code SessionStart hook: opens the console run for the session.

Sends at most the same POST /api/runs as post_tool_use.py, and nothing when the session
already has a cached run. Prints nothing and always exits 0.

Install: see integrations/claude-code/README.md.
"""

from __future__ import annotations

import json
import sys


def main() -> None:
    from post_tool_use import cache_path, create_run, read_cache, session_key

    session = session_key(json.load(sys.stdin))
    if session is None:
        return
    cache = cache_path(session)
    if not read_cache(cache):
        create_run(cache)


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass  # never block Claude Code
    sys.exit(0)
