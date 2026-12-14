#!/usr/bin/env python3
"""Tests for session_start.py, run against a local stub API. Standard library only.

Run: python3 integrations/claude-code/test_session_start.py
"""

from __future__ import annotations

import os
import unittest

import hook_harness as h


class SessionStartTest(h.Harness):
    def test_no_cache_creates_run(self) -> None:
        self.run_script(h.START, self.event(source="startup", cwd="/secret/cwd"))
        self.assertEqual([(m, p) for m, p, _ in self.stub.requests], [("POST", "/api/runs")])
        self.assertEqual(set(self.stub.requests[0][2]), {"task", "model", "source", "repo", "branch"})
        self.assertEqual(self.stub.requests[0][2]["source"], "claude_code")
        with open(self.cache_file()) as f:
            self.assertEqual(f.read(), "run-1")
        self.assertEqual(os.stat(self.cache_file()).st_mode & 0o777, 0o600)

    def test_cache_present_sends_nothing(self) -> None:
        self.put_cache("run-9")
        self.run_script(h.START, self.event(source="resume"))
        self.assertEqual(self.stub.requests, [])
        with open(self.cache_file()) as f:
            self.assertEqual(f.read(), "run-9")

    def test_full_sequence(self) -> None:
        self.run_script(h.START, self.event("seq"))
        self.run_script(h.TOOL, '{"session_id":"seq","tool_name":"Bash"}')
        self.run_script(h.END, self.event("seq", reason="other"))
        self.assertEqual([p for _, p, _ in self.stub.requests],
                         ["/api/runs", "/api/runs/run-1/events", "/api/runs/run-1/finish"])
        self.assertFalse(os.path.exists(self.cache_file("seq")))

    def test_api_unreachable(self) -> None:
        self.run_script(h.START, self.event(), url=self.unreachable_url())
        self.run_script(h.START, "not json", url=self.unreachable_url())

    def test_bad_stdin(self) -> None:
        self.check_bad_stdin(h.START)

    def test_no_leak(self) -> None:
        self.run_script(h.START, self.event("secret-session-id", cwd="/secret/cwd", source="startup"))
        wire = str(self.stub.requests)
        self.assertNotIn("secret-session-id", wire)
        self.assertNotIn("/secret/cwd", wire)

    def test_symlinked_cache_dir_refused(self) -> None:
        self.check_symlinked_dir(h.START)


if __name__ == "__main__":
    unittest.main()
