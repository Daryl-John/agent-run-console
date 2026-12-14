#!/usr/bin/env python3
"""Tests for redact.py. Standard library only. Fake secrets are built at runtime.

Run: python3 integrations/claude-code/test_redact.py
"""

from __future__ import annotations

import json
import time
import unittest

import redact

GHP = "gh" + "p_" + "x" * 36
AWS = "AK" + "IA" + "X" * 16
PEM_BEGIN = "-----BEGIN " + "RSA PRIVATE KEY-----"
PEM_END = "-----END " + "RSA PRIVATE KEY-----"


class RedactStringTest(unittest.TestCase):
    def test_key_value(self) -> None:
        self.assertEqual(redact.redact_string("API_TOKEN=abc123 next"), "API_TOKEN=[REDACTED] next")
        self.assertEqual(redact.redact_string("db_password=hunter2"), "db_password=[REDACTED]")
        self.assertEqual(redact.redact_string("MYSECRET="), "MYSECRET=[REDACTED]")

    def test_export_and_quotes(self) -> None:
        self.assertEqual(redact.redact_string("export AWS_SECRET_KEY=abc/def"), "export AWS_SECRET_KEY=[REDACTED]")
        self.assertEqual(redact.redact_string('PASSWORD="two words" x'), "PASSWORD=[REDACTED] x")
        self.assertEqual(redact.redact_string("PWD='a b c' x"), "PWD=[REDACTED] x")

    def test_authorization_header(self) -> None:
        self.assertEqual(redact.redact_string("Authorization: Bearer abc.def\nnext"), "Authorization: [REDACTED]\nnext")
        self.assertEqual(redact.redact_string("authorization: Basic dXNlcjpwYXNz"), "Authorization: [REDACTED]")
        self.assertEqual(redact.redact_string("AUTHORIZATION: token abc"), "Authorization: [REDACTED]")

    def test_authorization_curl(self) -> None:
        got = redact.redact_string('curl -H "Authorization: Bearer abc123" https://x')
        self.assertEqual(got, 'curl -H "Authorization: [REDACTED]" https://x')
        got = redact.redact_string("curl -H 'authorization: Basic abc' https://x")
        self.assertEqual(got, "curl -H 'Authorization: [REDACTED]' https://x")

    def test_token_prefixes(self) -> None:
        tokens = [
            "sk-" + "ant-" + "a1_" * 10,
            "sk-" + "b" * 24,
            GHP,
            "gh" + "o_" + "y" * 25,
            "gh" + "u_" + "y" * 25,
            "gh" + "s_" + "y" * 25,
            "gh" + "r_" + "y" * 25,
            "github" + "_pat_" + "Z9_" * 10,
            "xo" + "xa-" + "1" * 12,
            "xo" + "xb-" + "1-2" * 5,
            "xo" + "xp-" + "1" * 12,
            "xo" + "xr-" + "1" * 12,
            AWS,
            "glp" + "at-" + "q" * 22,
        ]
        for tok in tokens:
            with self.subTest(prefix=tok[:6]):
                self.assertEqual(redact.redact_string(f"see {tok}, ok"), "see [REDACTED], ok")

    def test_token_lookalikes_kept(self) -> None:
        for text in ["pip install sk-learn", "task-" + "a" * 30, "AK" + "IA" + "X" * 15, "ghp_short"]:
            self.assertEqual(redact.redact_string(text), text)

    def test_pem_with_end(self) -> None:
        text = f"before\n{PEM_BEGIN}\nAAAA\nBBBB\n{PEM_END}\nafter"
        self.assertEqual(redact.redact_string(text), "before\n[REDACTED PRIVATE KEY]\nafter")

    def test_pem_without_end(self) -> None:
        text = f"before\n{PEM_BEGIN}\nAAAA\nBBBB"
        self.assertEqual(redact.redact_string(text), "before\n[REDACTED PRIVATE KEY]")

    def test_non_secrets_left_alone(self) -> None:
        for text in ["PATH=/usr/bin", "HOME=/home/me", "ls -la /tmp", "FOO=bar BAZ=1", "just some ordinary text"]:
            self.assertEqual(redact.redact_string(text), text)

    def test_secret_after_non_secret_assignment(self) -> None:
        self.assertEqual(redact.redact_string("A=1 B_TOKEN=x C=2"), "A=1 B_TOKEN=[REDACTED] C=2")

    def test_precap(self) -> None:
        got = redact.redact_string("a" * (redact.PRE_CAP + 100))
        self.assertEqual(len(got), redact.PRE_CAP)

    def test_adversarial_input_is_fast(self) -> None:
        for text in ["TOKEN" * 20000, "TOKEN=\"" * 10000, "-----BEGIN " * 6000, "Authorization:\"" * 4000,
                     "a=" * 30000, "sk-" * 20000]:
            start = time.monotonic()
            redact.redact_string(text)
            self.assertLess(time.monotonic() - start, 2.0)


class PrepareTest(unittest.TestCase):
    def test_recursion(self) -> None:
        tool_input = {"a": {"b": ["X_TOKEN=1", {"c": "ok", "n": 5, "t": True, "z": None, "f": 1.5}]}}
        got, out = redact.prepare(tool_input, ["API_KEY=2", 7])
        self.assertEqual(got, {"a": {"b": ["X_TOKEN=[REDACTED]", {"c": "ok", "n": 5, "t": True, "z": None, "f": 1.5}]}})
        self.assertEqual(out, ["API_KEY=[REDACTED]", 7])

    def test_bare_string_response(self) -> None:
        self.assertEqual(redact.prepare({}, "got " + GHP)[1], "got [REDACTED]")

    def test_none_kept(self) -> None:
        self.assertEqual(redact.prepare(None, None), (None, None))

    def test_env_read(self) -> None:
        tool_input = {"file_path": "/repo/.env"}
        response = {"type": "text", "file": {"filePath": "/repo/.env", "content": "FOO=bar\nHELLO=world", "numLines": 2}}
        got_in, got_out = redact.prepare(tool_input, response)
        self.assertEqual(got_in, tool_input)
        self.assertEqual(got_out["file"]["filePath"], "/repo/.env")
        self.assertEqual(got_out["file"]["content"], "[REDACTED .env content]")
        self.assertEqual(got_out["file"]["numLines"], 2)
        self.assertNotIn("world", json.dumps(got_out))

    def test_env_write(self) -> None:
        got_in, _ = redact.prepare({"file_path": "/r/.env.local", "content": "FOO=bar"}, "ok")
        self.assertEqual(got_in, {"file_path": "/r/.env.local", "content": "[REDACTED .env content]"})

    def test_env_edit(self) -> None:
        got_in, _ = redact.prepare({"file_path": ".env.production", "old_string": "A=1", "new_string": "A=2"}, {})
        self.assertEqual(got_in["old_string"], "[REDACTED .env content]")
        self.assertEqual(got_in["new_string"], "[REDACTED .env content]")
        self.assertEqual(got_in["file_path"], ".env.production")

    def test_not_env_files(self) -> None:
        for path in ["/r/.envrc", "/r/env.example", "/r/foo.env", "/r/.environment"]:
            got_in, _ = redact.prepare({"file_path": path, "content": "FOO=bar"}, "ok")
            self.assertEqual(got_in["content"], "FOO=bar")

    def test_truncate_at_limit_unchanged(self) -> None:
        value = "x" * (redact.LIMIT - 2)  # two quotes make exactly LIMIT
        self.assertEqual(len(json.dumps(value)), redact.LIMIT)
        self.assertEqual(redact.prepare({}, value)[1], value)

    def test_truncate_over_limit(self) -> None:
        value = "x" * (redact.LIMIT - 1)
        total = len(json.dumps(value))
        got = redact.prepare({}, value)[1]
        self.assertIsInstance(got, str)
        self.assertTrue(got.endswith(f"\n[truncated: {total} chars, showing first {redact.LIMIT}]"))
        self.assertEqual(len(got), redact.LIMIT + len(f"\n[truncated: {total} chars, showing first {redact.LIMIT}]"))

    def test_structured_over_limit(self) -> None:
        got = redact.prepare({"command": "y" * 20000}, {})[0]
        self.assertIsInstance(got, str)
        self.assertIn("[truncated: ", got)

    def test_secret_past_cut_not_present(self) -> None:
        got = redact.prepare({}, "x" * 9000 + " " + GHP + " API_TOKEN=hunter2")[1]
        self.assertIn("[truncated", got)
        self.assertNotIn(GHP, got)
        self.assertNotIn("hunter2", got)

    def test_secret_straddling_cut_is_redacted(self) -> None:
        got = redact.prepare({}, "x" * (redact.LIMIT - 20) + " " + GHP)[1]
        self.assertNotIn("x" * 10 + GHP[:5], got.replace(" ", ""))
        self.assertNotIn(GHP[:10], got)


if __name__ == "__main__":
    unittest.main()
