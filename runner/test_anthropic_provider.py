import io
import json
import os
import unittest
import urllib.error
from contextlib import redirect_stderr
from unittest import mock

import anthropic_provider as ap
import runner

KEY = "sk-test-SENTINEL"


def usage(i=10, o=5):
    return {"input_tokens": i, "output_tokens": o}


def tool_use(name="search_tickets", args=None, id="toolu_1"):
    return {"content": [{"type": "text", "text": "ok"},
                        {"type": "tool_use", "id": id, "name": name, "input": args or {"query": "login"}}],
            "stop_reason": "tool_use", "usage": usage()}


def end_turn():
    return {"content": [{"type": "text", "text": "done"}], "stop_reason": "end_turn", "usage": usage(20, 7)}


def http_error(code, message):
    return urllib.error.HTTPError(ap.API_URL, code, "err", {}, io.BytesIO(
        json.dumps({"error": {"type": "x", "message": message}}).encode()))


class Loop(unittest.TestCase):
    def run_loop(self, responses, max_turns=10, max_tokens=50000):
        self.posts, self.sent = [], []
        queue = list(responses)

        def send(body, key):
            self.sent.append((json.loads(json.dumps(body)), key))
            r = queue.pop(0) if len(queue) > 1 or not getattr(self, "repeat", False) else queue[0]
            if isinstance(r, Exception):
                raise r
            return r

        with mock.patch.object(ap, "send", send):
            self.ok = ap.run_loop(lambda p, b: self.posts.append((p, json.loads(json.dumps(b)))) or {},
                                  "r1", "task", "m", KEY, max_turns, max_tokens)
        return [b for _, b in self.posts]

    def test_a_round_trip(self):
        steps = self.run_loop([tool_use(), end_turn()])
        self.assertTrue(self.ok)
        self.assertEqual([(s["kind"], s["name"]) for s in steps],
                         [("model", "Model call 1"), ("tool", "search_tickets"), ("model", "Model call 2")])
        self.assertEqual((steps[0]["tokens_in"], steps[0]["tokens_out"]), (10, 5))
        self.assertEqual((steps[2]["tokens_in"], steps[2]["tokens_out"]), (20, 7))
        self.assertEqual(steps[1]["input"], {"query": "login"})
        self.assertIn("results", steps[1]["output"])
        result = self.sent[1][0]["messages"][-1]["content"][0]
        self.assertEqual(result["type"], "tool_result")
        self.assertEqual(result["tool_use_id"], "toolu_1")
        self.assertNotIn("is_error", result)
        self.assertEqual(steps[0]["input"]["max_tokens"], ap.MAX_TOKENS_PER_REQUEST)
        self.assertEqual(steps[0]["output"]["stop_reason"], "tool_use")

    def test_b_failing_tool(self):
        steps = self.run_loop([tool_use("get_customer", {"customer_id": "nope"}),
                               tool_use("nonexistent", {}, "toolu_2"),
                               tool_use("update_ticket", {"bad": 1}, "toolu_3"), end_turn()])
        self.assertTrue(self.ok)
        tools = [s for s in steps if s["kind"] == "tool"]
        self.assertEqual(len(tools), 3)
        for t in tools:
            self.assertIn("error", t)
        for i in (1, 2, 3):
            r = self.sent[i][0]["messages"][-1]["content"][0]
            self.assertTrue(r["is_error"])

    def test_malformed_tool_use_block(self):
        bad = {"content": [{"type": "tool_use", "id": "toolu_9"}], "stop_reason": "tool_use", "usage": usage()}
        steps = self.run_loop([bad, end_turn()])
        self.assertTrue(self.ok)
        self.assertIn("error", steps[1])
        self.assertTrue(self.sent[1][0]["messages"][-1]["content"][0]["is_error"])

    def test_d_api_errors(self):
        for code in (500, 401):
            steps = self.run_loop([http_error(code, "boom")])
            self.assertFalse(self.ok)
            self.assertEqual(len(steps), 1)
            self.assertIn(str(code), steps[0]["error"])
            self.assertIn("boom", steps[0]["error"])
            self.assertIn("messages", steps[0]["input"])
        steps = self.run_loop([urllib.error.URLError("down")])
        self.assertFalse(self.ok)
        steps = self.run_loop([{"nope": 1}])
        self.assertFalse(self.ok)
        self.assertIn("Malformed", steps[0]["error"])

    def test_other_stop_reason(self):
        steps = self.run_loop([{"content": [], "stop_reason": "max_tokens", "usage": usage()}])
        self.assertFalse(self.ok)
        self.assertIn("max_tokens", steps[0]["error"])

    def test_e_turn_cap(self):
        self.repeat = True
        steps = self.run_loop([tool_use()], max_turns=2)
        self.assertFalse(self.ok)
        self.assertEqual(len(self.sent), 2)
        self.assertEqual(steps[-1]["name"], "Turn cap reached")
        self.assertIn("2", steps[-1]["error"])

    def test_f_token_cap(self):
        self.repeat = True
        steps = self.run_loop([tool_use()], max_tokens=20)
        self.assertFalse(self.ok)
        self.assertEqual(len(self.sent), 2)  # 15 tokens after call 1, 30 after call 2
        self.assertEqual(steps[-1]["name"], "Token cap reached")
        self.assertIn("20", steps[-1]["error"])

    def test_g_key_never_leaks(self):
        steps = self.run_loop([tool_use(), http_error(401, "bad key")])
        blob = json.dumps(self.posts)
        self.assertNotIn(KEY, blob)
        self.assertTrue(all(k == KEY for _, k in self.sent))

    def test_g_header_is_sentinel(self):
        seen = {}

        class Res:
            def __enter__(s): return s
            def __exit__(s, *a): pass
            def read(s): return json.dumps(end_turn()).encode()

        def urlopen(req, timeout):
            seen["req"] = req
            return Res()

        with mock.patch.object(ap.urllib.request, "urlopen", urlopen):
            ap.send({"model": "m"}, KEY)
        self.assertEqual(seen["req"].get_header("X-api-key"), KEY)
        self.assertEqual(seen["req"].get_header("Anthropic-version"), ap.ANTHROPIC_VERSION)
        self.assertEqual(seen["req"].full_url, ap.API_URL)


class Main(unittest.TestCase):
    def main(self, argv, env):
        posts = []
        full_env = {k: v for k, v in os.environ.items() if not k.startswith("ANTHROPIC_")}
        full_env.update(env)
        with mock.patch.dict(os.environ, full_env, clear=True), \
                mock.patch("sys.argv", ["runner.py", *argv]), \
                mock.patch.object(runner, "post", lambda p, b: posts.append((p, b)) or {"id": "r1"}), \
                mock.patch.object(ap, "send", lambda body, key: end_turn()):
            try:
                runner.main()
                code = 0
            except SystemExit as e:
                code = e.code
        return code, posts

    def test_c_missing_key(self):
        for env in ({}, {"ANTHROPIC_API_KEY": ""}):
            err = io.StringIO()
            with redirect_stderr(err):
                code, posts = self.main(["--provider", "anthropic"], env)
            self.assertTrue(code)
            self.assertEqual(posts, [])
            self.assertIn("ANTHROPIC_API_KEY", str(code))

    def test_h_model_resolution(self):
        env = {"ANTHROPIC_API_KEY": KEY, "ANTHROPIC_MODEL": "from-env"}
        _, posts = self.main(["--provider", "anthropic", "--model", "from-flag"], env)
        self.assertEqual(posts[0][1]["model"], "from-flag")
        _, posts = self.main(["--provider", "anthropic"], env)
        self.assertEqual(posts[0][1]["model"], "from-env")
        _, posts = self.main(["--provider", "anthropic"], {"ANTHROPIC_API_KEY": KEY})
        self.assertEqual(posts[0][1]["model"], ap.DEFAULT_MODEL)
        self.assertEqual(posts[-1], ("/api/runs/r1/finish", {"status": "passed", "eval_result": "pass"}))
        self.assertNotIn(KEY, json.dumps(posts))

    def test_failed_run_finish(self):
        with mock.patch.object(ap, "run_loop", lambda *a: False):
            _, posts = self.main(["--provider", "anthropic"], {"ANTHROPIC_API_KEY": KEY})
        self.assertEqual(posts[-1][1], {"status": "failed", "eval_result": "fail"})


if __name__ == "__main__":
    unittest.main()
