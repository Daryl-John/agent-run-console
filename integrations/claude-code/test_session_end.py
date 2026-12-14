#!/usr/bin/env python3
"""Tests for session_end.py, run against a local stub API. Standard library only.

Run: python3 integrations/claude-code/test_session_end.py
"""

from __future__ import annotations

import os
import unittest

import hook_harness as h


class SessionEndTest(h.Harness):
    def test_cache_present_finishes_run(self) -> None:
        self.stub.known.add("run-1")
        self.put_cache("run-1")
        self.run_script(h.END, self.event(reason="other"))
        self.assertEqual(self.stub.requests, [("POST", "/api/runs/run-1/finish", {"status": "done"})])
        self.assertFalse(os.path.exists(self.cache_file()))

    def test_no_cache_sends_nothing(self) -> None:
        self.run_script(h.END, self.event())
        self.assertEqual(self.stub.requests, [])

    def test_finish_errors_swallowed_cache_removed_no_retry(self) -> None:
        for code in (404, 409):
            self.stub.requests.clear()
            self.stub.finish_code = code
            self.put_cache("run-1")
            self.run_script(h.END, self.event())
            self.assertEqual(self.stub.requests, [("POST", "/api/runs/run-1/finish", {"status": "done"})])
            self.assertFalse(os.path.exists(self.cache_file()))

    def test_api_unreachable(self) -> None:
        self.check_unreachable(h.END)
        self.assertFalse(os.path.exists(self.cache_file()))

    def test_bad_stdin(self) -> None:
        self.check_bad_stdin(h.END)

    def test_no_leak(self) -> None:
        self.put_cache("run-1", "secret-session-id")
        self.run_script(h.END, self.event("secret-session-id", reason="logout", cwd="/secret/cwd"))
        self.assertEqual(len(self.stub.requests), 1)
        wire = str(self.stub.requests)
        for s in ("secret-session-id", "logout", "/secret/cwd"):
            self.assertNotIn(s, wire)

    def test_symlinked_cache_dir_refused(self) -> None:
        self.check_symlinked_dir(h.END)

    def test_symlink_at_cache_path_not_followed(self) -> None:
        victim = os.path.join(self.tmp, "victim")
        with open(victim, "w") as f:
            f.write("run-1")
        os.makedirs(self.cache_dir(), mode=0o700)
        os.symlink(victim, self.cache_file())
        self.run_script(h.END, self.event())
        with open(victim) as f:
            self.assertEqual(f.read(), "run-1")
        self.assertEqual(self.stub.requests, [])  # a symlink is not a cache


if __name__ == "__main__":
    unittest.main()
