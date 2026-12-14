#!/usr/bin/env python3
"""Tests for user_prompt_submit.py, run against a local stub API. Standard library only.

Run: python3 integrations/claude-code/test_user_prompt_submit.py
"""

from __future__ import annotations

import json
import os
import unittest

import hook_harness as h
from test_post_tool_use import AWS, GHP

EVENTS = "/api/runs/run-1/events"


class UserPromptSubmitTest(h.Harness):
    def put_cache(self, run_id: str, session: str = "s1") -> None:
        super().put_cache(run_id, session)
        self.stub.known.add(run_id)

    def prompt(self, text: object, session: str = "s1", **kw: str) -> None:
        stdin = json.dumps({"session_id": session, "prompt": text, "cwd": "/secret/cwd",
                            "transcript_path": "/secret/t.jsonl", "permission_mode": "default",
                            "hook_event_name": "UserPromptSubmit"})
        self.run_script(h.PROMPT, stdin, log_io="1", **kw)

    def test_a_plain_prompt_exact_body(self) -> None:
        self.put_cache("run-1")
        self.prompt("fix the bug")
        self.assertEqual(self.stub.requests, [("POST", EVENTS, {
            "kind": "model", "name": "user_prompt", "input": "fix the bug", "latency_ms": 0})])

    def test_b_secrets_redacted(self) -> None:
        self.put_cache("run-1")
        pw = "s3cr3t" + "value"
        self.prompt(f"use {GHP} and {AWS} with API_KEY={pw} please")
        self.assertEqual(self.stub.requests[0][2]["input"],
                         "use [REDACTED] and [REDACTED] with API_KEY=[REDACTED] please")
        wire = json.dumps(self.stub.requests)
        for secret in (GHP, AWS, pw):
            self.assertNotIn(secret, wire)

    def test_c_long_prompt_truncated(self) -> None:
        self.put_cache("run-1")
        self.prompt("a" * 9000)
        sent = self.stub.requests[0][2]["input"]
        total = len(json.dumps("a" * 9000))
        self.assertEqual(sent, json.dumps("a" * 9000)[:8192] + f"\n[truncated: {total} chars, showing first 8192]")

    def test_d_flag_off_sends_nothing(self) -> None:
        stdin = json.dumps({"session_id": "s1", "prompt": "API_KEY=" + "abc123xyz"})
        for log_io in (None, "0", ""):
            self.run_script(h.PROMPT, stdin, log_io=log_io)
            self.assertFalse(os.path.exists(self.cache_dir()))
        self.put_cache("run-1")
        for log_io in (None, "0", ""):
            self.run_script(h.PROMPT, stdin, log_io=log_io)
        self.assertEqual(self.stub.requests, [])

    def test_e_bad_stdin_with_flag(self) -> None:
        for stdin in ["not json", "", "[]", "42", "null"]:
            self.run_script(h.PROMPT, stdin, log_io="1")
        self.assertEqual(self.stub.requests, [])

    def test_e_unreachable_with_cache(self) -> None:
        self.put_cache("run-1")
        self.run_script(h.PROMPT, self.event(prompt="hi"), url=self.unreachable_url(), log_io="1")

    def test_e_unreachable_without_cache(self) -> None:
        self.run_script(h.PROMPT, self.event(prompt="hi"), url=self.unreachable_url(), log_io="1")

    def test_f_creates_run_once(self) -> None:
        self.prompt("one")
        self.prompt("two")
        self.assertEqual([(m, p) for m, p, _ in self.stub.requests],
                         [("POST", "/api/runs"), ("POST", EVENTS), ("POST", EVENTS)])
        self.assertEqual([b["input"] for _, _, b in self.stub.requests[1:]], ["one", "two"])

    def test_g_missing_or_blank_prompt_sends_nothing(self) -> None:
        self.put_cache("run-1")
        self.run_script(h.PROMPT, self.event(), log_io="1")
        for value in (None, 5, ["x"], {"a": 1}, "", "  \n\t"):
            self.prompt(value)
        self.assertEqual(self.stub.requests, [])

    def test_no_leak(self) -> None:
        self.put_cache("run-1")
        self.prompt("hi", session="s1")
        wire = str(self.stub.requests)
        for s in ("/secret/cwd", "t.jsonl", "permission_mode", "hook_event_name", "session_id"):
            self.assertNotIn(s, wire)

    def test_symlinked_cache_dir_refused(self) -> None:
        target = os.path.join(self.tmp, "elsewhere")
        os.mkdir(target, 0o700)
        os.symlink(target, self.cache_dir())
        self.prompt("hi")
        self.assertEqual(os.listdir(target), [])
        self.assertEqual(self.stub.requests, [])


if __name__ == "__main__":
    unittest.main()
