"""Shared test harness for the session hook tests: a stub API plus a subprocess runner.

Reuses the stub server from test_post_tool_use.py. Standard library only.
"""

from __future__ import annotations

import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import unittest

import test_post_tool_use as base

DIR = os.path.dirname(os.path.abspath(__file__))
START = os.path.join(DIR, "session_start.py")
END = os.path.join(DIR, "session_end.py")
TOOL = os.path.join(DIR, "post_tool_use.py")
PROMPT = os.path.join(DIR, "user_prompt_submit.py")


class FinishHandler(base.Handler):
    def do_POST(self) -> None:
        srv: FinishStub = self.server  # type: ignore[assignment]
        if srv.finish_code and self.path.endswith("/finish"):
            length = int(self.headers.get("Content-Length", 0))
            srv.requests.append(("POST", self.path, json.loads(self.rfile.read(length) or b"{}")))
            self.reply(srv.finish_code, {"error": "nope"})
            return
        super().do_POST()


class FinishStub(base.Stub):
    def __init__(self) -> None:
        super().__init__()
        self.RequestHandlerClass = FinishHandler
        self.finish_code = 0


class Harness(unittest.TestCase):
    def setUp(self) -> None:
        self.stub = FinishStub()
        threading.Thread(target=self.stub.serve_forever, daemon=True).start()
        self.addCleanup(self.stub.server_close)
        self.addCleanup(self.stub.shutdown)
        self.tmp = tempfile.mkdtemp()
        self.url = f"http://127.0.0.1:{self.stub.server_address[1]}"

    def run_script(self, script: str, stdin: str, url: str | None = None,
                   log_io: str | None = None) -> subprocess.CompletedProcess:
        env = {**os.environ, "TMPDIR": self.tmp, "CONSOLE_API": url or self.url}
        env.pop("CONSOLE_LOG_IO", None)
        if log_io is not None:
            env["CONSOLE_LOG_IO"] = log_io
        res = subprocess.run([sys.executable, script], input=stdin, capture_output=True,
                             text=True, env=env, timeout=30)
        self.assertEqual(res.returncode, 0)
        self.assertEqual(res.stdout, "")
        self.assertEqual(res.stderr, "")
        return res

    def cache_dir(self) -> str:
        return os.path.join(self.tmp, f"arc-claude-{os.getuid()}")

    def cache_file(self, session: str = "s1") -> str:
        return os.path.join(self.cache_dir(), f"{session}.id")

    def put_cache(self, run_id: str, session: str = "s1") -> None:
        os.makedirs(self.cache_dir(), mode=0o700, exist_ok=True)
        with open(self.cache_file(session), "w") as f:
            f.write(run_id)

    def event(self, session: str = "s1", **extra: str) -> str:
        return json.dumps({"session_id": session, **extra})

    def unreachable_url(self) -> str:
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            return f"http://127.0.0.1:{s.getsockname()[1]}"

    def check_bad_stdin(self, script: str) -> None:
        for stdin in ["not json", "", "[]", "42", "null"]:
            self.run_script(script, stdin)
        self.assertEqual(self.stub.requests, [])

    def check_unreachable(self, script: str) -> None:
        self.put_cache("run-1")
        self.run_script(script, self.event(), url=self.unreachable_url())
        self.run_script(script, "not json", url=self.unreachable_url())

    def check_symlinked_dir(self, script: str) -> None:
        target = os.path.join(self.tmp, "elsewhere")
        os.mkdir(target, 0o700)
        os.symlink(target, self.cache_dir())
        self.run_script(script, self.event())
        self.assertEqual(os.listdir(target), [])
        self.assertEqual(self.stub.requests, [])
