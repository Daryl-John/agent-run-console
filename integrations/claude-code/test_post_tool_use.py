"""Tests for post_tool_use.py, run as a subprocess (the directory name is not importable)."""

import glob
import json
import os
import socket
import subprocess
import sys
import tempfile
import unittest
import uuid

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "post_tool_use.py")


def closed_local_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class PostToolUseTest(unittest.TestCase):
    def test_exits_zero_when_api_unreachable(self) -> None:
        event = {"tool_name": "Bash", "session_id": f"test-{uuid.uuid4().hex}"}
        with tempfile.TemporaryDirectory() as tmp:
            env = {k: v for k, v in os.environ.items() if k != "CONSOLE_LOG_IO"}
            env["CONSOLE_API"] = f"http://127.0.0.1:{closed_local_port()}"
            env["TMPDIR"] = tmp
            res = subprocess.run([sys.executable, HOOK], input=json.dumps(event), env=env,
                                 capture_output=True, text=True, timeout=15)
            self.assertEqual(res.returncode, 0, res.stderr)
            self.assertEqual(glob.glob(os.path.join(tmp, "arc-claude-*.id")), [])


if __name__ == "__main__":
    unittest.main()
