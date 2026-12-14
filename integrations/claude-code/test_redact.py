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

    def test_escaped_quotes(self) -> None:
        self.assertEqual(redact.redact_string('TOKEN="ab \\"S3CR3T\\" cd" next'), "TOKEN=[REDACTED] next")
        self.assertEqual(redact.redact_string("SECRET='ab \\'S3CR3T\\' cd' next"), "SECRET=[REDACTED] next")

    def test_short_and_spaced_keys(self) -> None:
        cases = {"pw=hunter2 x": "pw=[REDACTED] x", "pass=hunter2 x": "pass=[REDACTED] x",
                 "passphrase=hunter2 x": "passphrase=[REDACTED] x",
                 "API_KEY = hunter2 x": "API_KEY = [REDACTED] x",
                 'api_key = "hunter 2" x': 'api_key = [REDACTED] x',
                 "api_key:hunter2 x": "api_key:[REDACTED] x"}
        for text, want in cases.items():
            self.assertEqual(redact.redact_string(text), want)

    def test_flags(self) -> None:
        self.assertEqual(redact.redact_string("mysql --password hunter2 -h db"), "mysql --password [REDACTED] -h db")
        self.assertEqual(redact.redact_string("x --api-token 'a b' y"), "x --api-token [REDACTED] y")
        self.assertEqual(redact.redact_string("x --verbose hunter2"), "x --verbose hunter2")

    def test_url_userinfo(self) -> None:
        got = redact.redact_string("DATABASE_URL=" + "postgres://admin:" + "hunter2" + "@db:5432/x")
        self.assertEqual(got, "DATABASE_URL=postgres://admin:[REDACTED]@db:5432/x")
        self.assertEqual(redact.redact_string("git clone https://user@host/x"), "git clone https://user@host/x")

    def test_curl_user(self) -> None:
        self.assertEqual(redact.redact_string("curl -u admin:hunter2 https://x"), "curl -u [REDACTED] https://x")
        self.assertEqual(redact.redact_string("curl --user admin:hunter2 x"), "curl --user [REDACTED] x")
        self.assertEqual(redact.redact_string("git push -u origin main"), "git push -u origin main")

    def test_other_headers(self) -> None:
        self.assertEqual(redact.redact_string("Cookie: sid=hunter2; a=b\nnext"), "Cookie: [REDACTED]\nnext")
        self.assertEqual(redact.redact_string('curl -H "X-Api-Key: hunter2" u'), 'curl -H "X-Api-Key: [REDACTED]" u')
        self.assertEqual(redact.redact_string("set-cookie: sid=hunter2"), "set-cookie: [REDACTED]")

    def test_more_token_formats(self) -> None:
        jwt = "ey" + "J" + "a" * 10 + ".ey" + "J" + "b" * 10 + "." + "c" * 10
        tokens = ["sk_" + "live_" + "A1" * 10, "sk_" + "test_" + "A1" * 10, jwt,
                  "AI" + "za" + "x" * 35, "np" + "m_" + "x" * 36]
        for tok in tokens:
            with self.subTest(tok=tok[:7]):
                self.assertEqual(redact.redact_string(f"see {tok}, ok"), "see [REDACTED], ok")

    def test_adversarial_new_patterns(self) -> None:
        for text in ["eyJaaaaa-" * 7000, "a://u:" * 10000, "-u " * 20000, "--x " * 15000, "x" * 60000 + " ",
                     "a" * 30000 + ":" * 30000, "k " * 30000 + "=", "a:" * 30000, "\\" * 60000,
                     'TOKEN="' + "\\\"" * 30000, "Cookie:" * 9000]:
            start = time.monotonic()
            redact.redact_string(text)
            self.assertLess(time.monotonic() - start, 2.0)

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

    def test_env_variants(self) -> None:
        for path in ["/r/.envrc", "/r/prod.env", "/r/.env.test"]:
            got_in, _ = redact.prepare({"file_path": path, "content": "FOO=bar"}, "ok")
            self.assertEqual(got_in["content"], "[REDACTED .env content]", path)

    def test_env_edit(self) -> None:
        got_in, _ = redact.prepare({"file_path": ".env.production", "old_string": "A=1", "new_string": "A=2"}, {})
        self.assertEqual(got_in["old_string"], "[REDACTED .env content]")
        self.assertEqual(got_in["new_string"], "[REDACTED .env content]")
        self.assertEqual(got_in["file_path"], ".env.production")

    def test_not_env_files(self) -> None:
        for path in ["/r/env.example", "/r/.environment", "/r/envfile", "/r/.env.d/x.txt"]:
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
