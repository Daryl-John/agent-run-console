#!/usr/bin/env python3
"""Tests for runner.py, run against a local stub API. Standard library only.

Run: python3 -m unittest discover -s runner -p 'test_*.py'
"""

from __future__ import annotations

import contextlib
import http.server
import io
import json
import os
import tempfile
import threading
import unittest
from unittest import mock

import runner
import tools


class Stub(http.server.ThreadingHTTPServer):
    def __init__(self) -> None:
        super().__init__(("127.0.0.1", 0), Handler)
        self.requests: list[tuple[str, dict]] = []


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args: object) -> None:
        pass

    def do_POST(self) -> None:
        srv: Stub = self.server  # type: ignore[assignment]
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        srv.requests.append((self.path, body))
        data = json.dumps({"id": "run-1"}).encode()
        self.send_response(201)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def ok_customer(customer_id: str) -> dict:
    return tools.CUSTOMERS[customer_id]


def failing_customer(customer_id: str) -> dict:
    raise TimeoutError("crm-demo timed out after 1.0 s")


class EvaluateTest(unittest.TestCase):
    def ev(self, **kw: object) -> tuple[bool, str]:
        args = dict(exc=None, capped=False, max_turns=10, tool_errors=0, answer="(mock) hi",
                    expect_contains=None, expect_file=None)
        args.update(kw)
        return runner.evaluate(**args)  # type: ignore[arg-type]

    def test_pass(self) -> None:
        self.assertEqual(self.ev(expect_contains="mock"), (True, 'no errors; final answer contains "mock"'))

    def test_substring_fail(self) -> None:
        ok, reason = self.ev(expect_contains="Mock")
        self.assertFalse(ok)
        self.assertIn('"Mock"', reason)

    def test_file(self) -> None:
        with tempfile.NamedTemporaryFile() as f:
            self.assertTrue(self.ev(expect_file=f.name)[0])
        ok, reason = self.ev(expect_file="/no/such/file")
        self.assertFalse(ok)
        self.assertIn("/no/such/file", reason)

    def test_first_cause_wins(self) -> None:
        self.assertEqual(self.ev(exc=ValueError("boom"), capped=True, tool_errors=1)[1], "ValueError: boom")
        self.assertEqual(self.ev(capped=True, tool_errors=1, max_turns=1)[1], "turn cap reached (1 model calls)")
        self.assertEqual(self.ev(tool_errors=1, expect_contains="zzz")[1], "1 step error(s)")


class RunnerTest(unittest.TestCase):
    def setUp(self) -> None:
        self.stub = Stub()
        threading.Thread(target=self.stub.serve_forever, daemon=True).start()
        self.addCleanup(self.stub.server_close)
        self.addCleanup(self.stub.shutdown)
        for p in (
            mock.patch.object(runner, "API", f"http://127.0.0.1:{self.stub.server_address[1]}"),
            mock.patch("time.sleep"),
            mock.patch.dict(runner.TOOLS, {"get_customer": ok_customer}),
        ):
            p.start()
            self.addCleanup(p.stop)

    def run_main(self, *argv: str) -> tuple[str, list[dict], dict]:
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            runner.main(list(argv))
        posts = [b for path, b in self.stub.requests if path.endswith("/events")]
        finish = [b for path, b in self.stub.requests if path.endswith("/finish")]
        self.assertEqual(len(finish), 1)
        return out.getvalue(), posts, finish[0]

    def test_run_id_attaches_to_existing_run(self) -> None:
        with mock.patch.object(runner, "post", wraps=runner.post) as post:
            self.run_main("--run-id=abc", "--provider=mock")
        paths = [c.args[0] for c in post.call_args_list]
        self.assertNotIn("/api/runs", paths)
        self.assertTrue(paths)
        self.assertTrue(all(p.startswith("/api/runs/abc/") for p in paths))
        self.assertEqual(paths[-1], "/api/runs/abc/finish")

    def test_pass(self) -> None:
        _, posts, finish = self.run_main("--expect-contains", "(mock)")
        self.assertEqual(finish, {"status": "passed", "eval_result": "pass"})
        self.assertEqual(posts[-1]["name"], "eval_check")
        self.assertNotIn("error", posts[-1])
        self.assertTrue(posts[-1]["output"]["passed"])

    def test_expect_contains_fail(self) -> None:
        out, posts, finish = self.run_main("--expect-contains", "no-such-text")
        self.assertEqual(finish, {"status": "failed", "eval_result": "fail"})
        self.assertIn("no-such-text", posts[-1]["error"])
        self.assertIn("failed", out)

    def test_expect_file_fail(self) -> None:
        missing = os.path.join(tempfile.gettempdir(), "runner-test-missing-file")
        _, posts, finish = self.run_main("--expect-file", missing)
        self.assertEqual(finish["status"], "failed")
        self.assertIn(missing, posts[-1]["error"])

    def test_expect_file_pass(self) -> None:
        with tempfile.NamedTemporaryFile() as f:
            _, posts, finish = self.run_main("--expect-file", f.name)
        self.assertEqual(finish, {"status": "passed", "eval_result": "pass"})
        self.assertNotIn("error", posts[-1])

    def test_tool_error(self) -> None:
        with mock.patch.dict(runner.TOOLS, {"get_customer": failing_customer}):
            _, posts, finish = self.run_main()
        self.assertEqual(finish, {"status": "failed", "eval_result": "fail"})
        self.assertEqual(posts[-1]["error"], "1 step error(s)")

    def test_model_exception(self) -> None:
        def boom(_model: str, _prompt: str) -> tuple[str, int, int]:
            raise ConnectionError("ollama is down")

        with mock.patch.dict(runner.PROVIDERS, {"mock": boom}):
            _, posts, finish = self.run_main()
        self.assertEqual(finish, {"status": "failed", "eval_result": "fail"})
        self.assertIn("ollama is down", posts[-1]["error"])

    def test_turn_cap(self) -> None:
        _, posts, finish = self.run_main("--max-turns", "1")
        self.assertEqual(finish["status"], "failed")
        self.assertIn("turn cap reached (1 model calls)", posts[-1]["error"])
        self.assertEqual(len([p for p in posts if p["kind"] == "model"]), 1)
        self.assertEqual(posts[-1]["name"], "eval_check")

    def test_max_turns_must_be_positive(self) -> None:
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
            runner.main(["--max-turns", "0"])


if __name__ == "__main__":
    unittest.main()
