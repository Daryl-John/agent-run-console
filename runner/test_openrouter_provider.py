import io
import json
import os
import unittest
import urllib.parse
import urllib.error
from contextlib import redirect_stderr
from unittest import mock

import openrouter_provider as op
import runner

KEY = "sk-test-SENTINEL"


def usage(p=10, c=5):
    return {"prompt_tokens": p, "completion_tokens": c}


def call(name="search_tickets", args='{"query": "login"}', id="call_1"):
    return {"id": id, "type": "function", "function": {"name": name, "arguments": args}}


def tool_calls(*calls):
    return {"choices": [{"message": {"role": "assistant", "content": None, "tool_calls": list(calls)},
                         "finish_reason": "tool_calls"}], "usage": usage()}


def stop():
    return {"choices": [{"message": {"role": "assistant", "content": "done"}, "finish_reason": "stop"}],
            "usage": usage(20, 7)}


def http_error(code, message):
    return urllib.error.HTTPError(op.API_URL, code, "err", {}, io.BytesIO(
        json.dumps({"error": {"message": message}}).encode()))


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

        with mock.patch.object(op, "send", send):
            self.ok = op.run_loop(lambda p, b: self.posts.append((p, json.loads(json.dumps(b)))) or {},
                                  "r1", "task", "vendor/m:free", KEY, max_turns, max_tokens)
        return [b for _, b in self.posts]

    def test_round_trip(self):
        steps = self.run_loop([tool_calls(call()), stop()])
        self.assertTrue(self.ok)
        self.assertEqual([(s["kind"], s["name"]) for s in steps],
                         [("model", "Model call 1"), ("tool", "search_tickets"), ("model", "Model call 2")])
        self.assertEqual((steps[0]["tokens_in"], steps[0]["tokens_out"]), (10, 5))
        self.assertEqual((steps[2]["tokens_in"], steps[2]["tokens_out"]), (20, 7))
        self.assertEqual(steps[1]["input"], {"query": "login"})
        self.assertIn("results", steps[1]["output"])
        first = self.sent[0][0]
        self.assertEqual(set(first), {"model", "max_tokens", "messages", "tools"})
        self.assertEqual(first["model"], "vendor/m:free")
        self.assertEqual(first["max_tokens"], op.MAX_TOKENS_PER_REQUEST)
        self.assertEqual([m["role"] for m in first["messages"]], ["system", "user"])
        self.assertEqual(first["messages"][1]["content"], "task")
        self.assertEqual([t["function"]["name"] for t in first["tools"]],
                         ["search_tickets", "get_customer", "update_ticket"])
        for t in first["tools"]:
            self.assertEqual(t["type"], "function")
            self.assertEqual(t["function"]["parameters"]["type"], "object")
        second = self.sent[1][0]["messages"]
        self.assertEqual([m["role"] for m in second], ["system", "user", "assistant", "tool"])
        self.assertEqual(second[3]["tool_call_id"], "call_1")
        self.assertIn("results", json.loads(second[3]["content"]))

    def test_failing_tool_and_bad_arguments(self):
        steps = self.run_loop([
            tool_calls(call("get_customer", '{"customer_id": "nope"}'),
                       call("nonexistent", "{}", "call_2"),
                       call("update_ticket", '{"bad": 1}', "call_3"),
                       call("search_tickets", "not json", "call_4")),
            stop()])
        self.assertTrue(self.ok)
        tools = [s for s in steps if s["kind"] == "tool"]
        self.assertEqual(len(tools), 4)
        for t in tools:
            self.assertIn("error", t)
        msgs = self.sent[1][0]["messages"][3:]
        self.assertEqual([m["tool_call_id"] for m in msgs], ["call_1", "call_2", "call_3", "call_4"])
        self.assertTrue(all(m["role"] == "tool" and m["content"] for m in msgs))

    def test_api_errors(self):
        for code in (500, 401):
            steps = self.run_loop([http_error(code, "boom")])
            self.assertFalse(self.ok)
            self.assertEqual(len(steps), 1)
            self.assertEqual(steps[0]["error"], f"OpenRouter API error {code}: boom")
            self.assertIn("messages", steps[0]["input"])
        steps = self.run_loop([urllib.error.URLError("down")])
        self.assertFalse(self.ok)
        self.assertEqual(steps[0]["error"], "OpenRouter API unreachable: down")
        steps = self.run_loop([TimeoutError()])
        self.assertFalse(self.ok)
        self.assertEqual(steps[0]["error"], "OpenRouter API timed out")
        steps = self.run_loop([json.JSONDecodeError("bad", "", 0)])
        self.assertFalse(self.ok)
        self.assertIn("Malformed OpenRouter response", steps[0]["error"])
        steps = self.run_loop([{"nope": 1}])
        self.assertFalse(self.ok)
        self.assertIn("Malformed", steps[0]["error"])
        steps = self.run_loop([{"choices": [{"message": {}, "finish_reason": "tool_calls"}],
                                "usage": usage()}])
        self.assertFalse(self.ok)
        self.assertIn("Malformed", steps[0]["error"])

    def test_error_message_containing_key_is_redacted(self):
        steps = self.run_loop([http_error(401, f"Invalid key {KEY}")])
        self.assertFalse(self.ok)
        self.assertIn("401", steps[0]["error"])
        self.assertNotIn(KEY, json.dumps(self.posts))

    def test_other_finish_reason(self):
        resp = {"choices": [{"message": {"content": "x"}, "finish_reason": "length"}], "usage": usage()}
        steps = self.run_loop([resp])
        self.assertFalse(self.ok)
        self.assertIn("length", steps[0]["error"])

    def test_turn_cap(self):
        self.repeat = True
        steps = self.run_loop([tool_calls(call())], max_turns=2)
        self.assertFalse(self.ok)
        self.assertEqual(len(self.sent), 2)
        self.assertEqual(steps[-1]["name"], "Turn cap reached")
        self.assertIn("2", steps[-1]["error"])

    def test_token_cap(self):
        self.repeat = True
        steps = self.run_loop([tool_calls(call())], max_tokens=20)
        self.assertFalse(self.ok)
        self.assertEqual(len(self.sent), 2)  # 15 tokens after call 1, 30 after call 2
        self.assertEqual(steps[-1]["name"], "Token cap reached")
        self.assertIn("20", steps[-1]["error"])

    def test_key_never_leaks(self):
        self.run_loop([tool_calls(call()), http_error(401, "bad key")])
        self.assertNotIn(KEY, json.dumps(self.posts))
        self.assertTrue(all(k == KEY for _, k in self.sent))

    def test_request_goes_to_openrouter_with_bearer_key(self):
        seen = {}

        class Res:
            def __enter__(s): return s
            def __exit__(s, *a): pass
            def read(s): return json.dumps(stop()).encode()

        def urlopen(req, timeout):
            seen["req"], seen["timeout"] = req, timeout
            return Res()

        with mock.patch.object(op.urllib.request, "urlopen", urlopen):
            op.send({"model": "m"}, KEY)
        req = seen["req"]
        self.assertEqual(urllib.parse.urlparse(req.full_url).hostname, "openrouter.ai")
        self.assertEqual(req.full_url, op.API_URL)
        self.assertEqual(req.get_header("Authorization"), f"Bearer {KEY}")
        self.assertEqual(req.get_header("Content-type"), "application/json")
        self.assertEqual(sorted(k.lower() for k in req.headers), ["authorization", "content-type"])
        self.assertTrue(seen["timeout"])


class Main(unittest.TestCase):
    def main(self, argv, env):
        posts, sends = [], []
        full_env = {k: v for k, v in os.environ.items()
                    if not k.startswith(("ANTHROPIC_", "OPENROUTER_"))}
        full_env.update(env)

        def send(body, key):
            sends.append(key)
            return stop()

        with mock.patch.dict(os.environ, full_env, clear=True), \
                mock.patch("sys.argv", ["runner.py", *argv]), \
                mock.patch.object(runner, "post", lambda p, b: posts.append((p, b)) or {"id": "r1"}), \
                mock.patch.object(op, "send", send):
            try:
                runner.main()
                code = 0
            except SystemExit as e:
                code = e.code
        self.sends = sends
        return code, posts

    def test_missing_key(self):
        for env in ({}, {"OPENROUTER_API_KEY": ""}, {"ANTHROPIC_API_KEY": KEY}):
            err = io.StringIO()
            with redirect_stderr(err):
                code, posts = self.main(["--provider", "openrouter", "--model", "x"], env)
            self.assertTrue(code)
            self.assertEqual(posts, [])
            self.assertEqual(self.sends, [])
            self.assertEqual(code, "OPENROUTER_API_KEY is not set; export it to use --provider openrouter")
            self.assertNotIn(KEY, str(code) + err.getvalue())

    def test_model_required(self):
        err = io.StringIO()
        with redirect_stderr(err):
            code, posts = self.main(["--provider", "openrouter"], {"OPENROUTER_API_KEY": KEY})
        self.assertTrue(code)
        self.assertEqual(posts, [])
        self.assertIn("--model", err.getvalue())
        self.assertNotIn(KEY, err.getvalue())

    def test_run_passes(self):
        code, posts = self.main(["--provider", "openrouter", "--model", "vendor/m"],
                                {"OPENROUTER_API_KEY": KEY})
        self.assertEqual(code, 0)
        self.assertEqual(self.sends, [KEY])
        self.assertEqual(posts[0][1]["model"], "vendor/m")
        self.assertEqual(posts[-1], ("/api/runs/r1/finish", {"status": "passed", "eval_result": "pass"}))
        self.assertNotIn(KEY, json.dumps(posts))

    def test_failed_run_finish(self):
        with mock.patch.object(op, "run_loop", lambda *a: False):
            _, posts = self.main(["--provider", "openrouter", "--model", "x"], {"OPENROUTER_API_KEY": KEY})
        self.assertEqual(posts[-1][1], {"status": "failed", "eval_result": "fail"})


if __name__ == "__main__":
    unittest.main()
