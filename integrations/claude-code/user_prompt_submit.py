#!/usr/bin/env python3
"""Claude Code UserPromptSubmit hook: posts each user prompt to the console as a step.

Does nothing at all unless CONSOLE_LOG_IO=1. Then the prompt is redacted and truncated by
redact.py first (best-effort; free text is much weaker than KEY=value pairs) and sent as a
`model` step named `user_prompt`. Prints nothing (UserPromptSubmit stdout is added to Claude's
context) and always exits 0.

Install: see integrations/claude-code/README.md.
"""

from __future__ import annotations

import json
import os
import sys


def main() -> None:
    if os.environ.get("CONSOLE_LOG_IO") != "1":
        return
    from post_tool_use import send, session_key

    event = json.load(sys.stdin)
    session = session_key(event)
    if session is None:
        return
    prompt = event.get("prompt")
    if not isinstance(prompt, str) or not prompt.strip():
        return
    import redact  # inside main() so a missing module takes the never-block path

    text = redact.truncate(redact.redact_string(prompt))
    send(session, {"kind": "model", "name": "user_prompt", "input": text, "latency_ms": 0})


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass  # never block Claude Code
    sys.exit(0)
