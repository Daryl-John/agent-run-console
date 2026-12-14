#!/usr/bin/env python3
"""Tests for post_tool_use.py, run against a local stub API. Standard library only.

Run: python3 integrations/claude-code/test_post_tool_use.py
"""

from __future__ import annotations

import http.server
import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "post_tool_use.py")


class Stub(http.server.ThreadingHTTPServer):
    def __init__(self) -> None:
        super().__init__(("127.0.0.1", 0), Handler)
        self.requests: list[tuple[str, str, dict]] = []
        self.known: set[str] = set()
        self.always_404 = False
        self.next_id = 1


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args: object) -> None:
        pass

    def do_POST(self) -> None:
        srv: Stub = self.server  # type: ignore[assignment]
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        srv.requests.append(("POST", self.path, body))
        if self.path == "/api/runs":
            rid = f"run-{srv.next_id}"
            srv.next_id += 1
            srv.known.add(rid)
            self.reply(201, {"id": rid})
            return
        rid = self.path.split("/")[3]
        if srv.always_404 or rid not in srv.known:
            self.reply(404, {"error": "not found"})
        else:
            self.reply(201, {})

    def reply(self, code: int, obj: dict) -> None:
        data = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


class HookTest(unittest.TestCase):
    def setUp(self) -> None:
        self.stub = Stub()
        threading.Thread(target=self.stub.serve_forever, daemon=True).start()
        self.addCleanup(self.stub.server_close)
        self.addCleanup(self.stub.shutdown)
        self.tmp = tempfile.mkdtemp()
        self.url = f"http://127.0.0.1:{self.stub.server_address[1]}"

    def run_hook(self, stdin: str, url: str | None = None, **env: str) -> subprocess.CompletedProcess:
        e = {**os.environ, "TMPDIR": self.tmp, "CONSOLE_API": url or self.url}
        e.pop("CONSOLE_LOG_IO", None)
        e.update(env)
        return subprocess.run([sys.executable, HOOK], input=stdin, capture_output=True,
                              text=True, env=e, timeout=30)

    def assert_silent(self, res: subprocess.CompletedProcess) -> None:
        self.assertEqual(res.returncode, 0)
        self.assertEqual(res.stdout, "")
        self.assertEqual(res.stderr, "")

    def cache_files(self) -> list[str]:
        d = self.cache_dir()
        return sorted(os.listdir(d)) if os.path.isdir(d) else []

    def cache_dir(self) -> str:
        return os.path.join(self.tmp, f"arc-claude-{os.getuid()}")

    def event(self, session: str = "s1") -> str:
        return json.dumps({"session_id": session, "tool_name": "Bash",
                           "tool_input": {"command": "ls"}, "tool_response": "ok"})

    def test_valid_payload(self) -> None:
        self.assert_silent(self.run_hook(self.event()))
        paths = [r[1] for r in self.stub.requests]
        self.assertEqual(paths, ["/api/runs", "/api/runs/run-1/events"])
        self.assertEqual(set(self.stub.requests[0][2]), {"task", "model", "source", "repo", "branch"})
        self.assertEqual(self.stub.requests[1][2], {"kind": "tool", "name": "Bash", "latency_ms": 0})
        self.assertNotIn("s1", json.dumps(self.stub.requests))

    def test_log_io_keys(self) -> None:
        self.assert_silent(self.run_hook(self.event()))
        self.assertEqual(set(self.stub.requests[1][2]), {"kind", "name", "latency_ms"})
        self.stub.requests.clear()
        self.assert_silent(self.run_hook(self.event(), CONSOLE_LOG_IO="1"))
        self.assertEqual(set(self.stub.requests[0][2]), {"kind", "name", "latency_ms", "input", "output"})

    def test_bad_stdin(self) -> None:
        for stdin in ["not json", "", "[]", "42", "null"]:
            self.assert_silent(self.run_hook(stdin))
        self.assertEqual(self.stub.requests, [])

    def test_missing_session_id(self) -> None:
        for stdin in ['{"tool_name":"Bash"}', '{"session_id":7,"tool_name":"Bash"}']:
            self.assert_silent(self.run_hook(stdin))
        self.assertEqual(self.cache_files(), ["none.id"])

    def test_hostile_session_id(self) -> None:
        parent = os.path.dirname(self.tmp)
        before = set(os.listdir(parent))
        self.assert_silent(self.run_hook(self.event("../../evil/x")))
        files = self.cache_files()
        self.assertEqual(len(files), 1)
        self.assertRegex(files[0], r"^[A-Za-z0-9_-]+\.id$")
        self.assertEqual(set(os.listdir(parent)), before)
        self.assertEqual(os.listdir(self.tmp), [os.path.basename(self.cache_dir())])
        self.assertEqual(os.stat(self.cache_dir()).st_mode & 0o777, 0o700)

    def test_long_session_id(self) -> None:
        self.assert_silent(self.run_hook(self.event("a" * 500)))
        self.assertEqual(len(self.cache_files()[0]), len(".id") + 128)

    def test_api_unreachable(self) -> None:
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        self.assert_silent(self.run_hook(self.event(), url=f"http://127.0.0.1:{port}"))

    def test_stale_cached_id(self) -> None:
        os.mkdir(self.cache_dir(), 0o700)
        with open(os.path.join(self.cache_dir(), "s1.id"), "w") as f:
            f.write("gone")
        self.assert_silent(self.run_hook(self.event()))
        self.assertEqual([(m, p) for m, p, _ in self.stub.requests],
                         [("POST", "/api/runs/gone/events"), ("POST", "/api/runs"),
                          ("POST", "/api/runs/run-1/events")])
        self.assertEqual(self.stub.requests[0][2], self.stub.requests[2][2])
        with open(os.path.join(self.cache_dir(), "s1.id")) as f:
            self.assertEqual(f.read(), "run-1")
        self.assertEqual(self.cache_files(), ["s1.id"])
        self.assertEqual(os.stat(os.path.join(self.cache_dir(), "s1.id")).st_mode & 0o777, 0o600)

    def test_symlink_at_cache_path_not_followed(self) -> None:
        victim = os.path.join(self.tmp, "victim")
        with open(victim, "w") as f:
            f.write("keep")
        os.mkdir(self.cache_dir(), 0o700)
        link = os.path.join(self.cache_dir(), "s1.id")
        os.symlink(victim, link)
        self.assert_silent(self.run_hook(self.event()))
        with open(victim) as f:
            self.assertEqual(f.read(), "keep")
        self.assertFalse(os.path.islink(link))
        with open(link) as f:
            self.assertEqual(f.read(), "run-1")
        self.assertEqual([r[1] for r in self.stub.requests], ["/api/runs", "/api/runs/run-1/events"])

    def test_symlinked_cache_dir_refused(self) -> None:
        target = os.path.join(self.tmp, "elsewhere")
        os.mkdir(target, 0o700)
        os.symlink(target, self.cache_dir())
        self.assert_silent(self.run_hook(self.event()))
        self.assertEqual(os.listdir(target), [])
        self.assertEqual(self.stub.requests, [])

    def test_retry_once_only(self) -> None:
        self.stub.always_404 = True
        self.assert_silent(self.run_hook(self.event()))
        paths = [r[1] for r in self.stub.requests]
        self.assertEqual(paths, ["/api/runs", "/api/runs/run-1/events",
                                 "/api/runs", "/api/runs/run-2/events"])


if __name__ == "__main__":
    unittest.main()
