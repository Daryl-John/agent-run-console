#!/usr/bin/env python3
"""Claude Code SessionEnd hook: finishes the console run for the session.

Sends only POST /api/runs/{id}/finish with {"status": "done"}, once, and only when the
session has a cached run. Then removes the cache file. Prints nothing and always exits 0.

Install: see integrations/claude-code/README.md.
"""

from __future__ import annotations

import json
import os
import sys


def main() -> None:
    from post_tool_use import cache_path, post, read_cache, session_key

    session = session_key(json.load(sys.stdin))
    if session is None:
        return
    cache = cache_path(session)
    run_id = read_cache(cache)
    if not run_id:
        return
    try:
        post(f"/api/runs/{run_id}/finish", {"status": "done"})
    finally:
        os.unlink(cache)  # removes a symlink itself, never its target


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass  # never block Claude Code
    sys.exit(0)
