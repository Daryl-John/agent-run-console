#!/usr/bin/env python3
"""Agent runner: works a task and posts every model call and tool call to the API.

Scaffold version: the tool sequence is scripted, and the model is called for the
planning and drafting steps. A real tool-calling loop (the model picks the tools,
through MCP) replaces the script in roadmap step 3.

Standard library only, so it runs anywhere:
    python3 runner/runner.py --task "Triage support ticket" --provider mock
    python3 runner/runner.py --provider ollama --model <name>
    python3 runner/runner.py --run-id <id>    # work a run the API already created (used by POST /api/launch)
    ANTHROPIC_API_KEY=... python3 runner/runner.py --provider anthropic
    OPENROUTER_API_KEY=... python3 runner/runner.py --provider openrouter --model <id>

The run passes only if no step errored and the optional expectations hold:
    python3 runner/runner.py --expect-contains "reply" --expect-file out.txt --max-turns 5
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import time
import urllib.request

import anthropic_provider
import openrouter_provider
from tools import TOOLS

API = os.environ.get("CONSOLE_API", "http://localhost:8080")


def post(path: str, body: dict) -> dict:
    req = urllib.request.Request(
        f"{API}{path}",
        data=json.dumps(body).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=30) as res:
        return json.loads(res.read())


# --- model providers --------------------------------------------------------

def call_mock(_model: str, prompt: str) -> tuple[str, int, int]:
    time.sleep(0.3)
    return f"(mock) {prompt[:60]}", len(prompt) // 4, 40


def call_ollama(model: str, prompt: str) -> tuple[str, int, int]:
    host = os.environ.get("OLLAMA_HOST", "http://localhost:11434")
    req = urllib.request.Request(
        f"{host}/api/chat",
        data=json.dumps({"model": model, "stream": False,
                         "messages": [{"role": "user", "content": prompt}]}).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=300) as res:
        out = json.loads(res.read())
    return out["message"]["content"], out.get("prompt_eval_count", 0), out.get("eval_count", 0)


PROVIDERS = {"mock": call_mock, "ollama": call_ollama}
# "anthropic" and "openrouter" are hosted providers with their own loops (see main).


# --- the run -----------------------------------------------------------------

class TurnCapReached(Exception):
    pass


class RunState:
    """What the check needs to know about the run so far."""

    def __init__(self, max_turns: int) -> None:
        self.max_turns = max_turns
        self.turns = 0
        self.tool_errors = 0
        self.answer = ""
        self.capped = False


def evaluate(exc: BaseException | None, capped: bool, max_turns: int, tool_errors: int,
             answer: str, expect_contains: str | None, expect_file: str | None) -> tuple[bool, str]:
    """Decide pass or fail. The reason names the first cause that applies."""
    if exc is not None:
        return False, f"{type(exc).__name__}: {exc}"
    if capped:
        return False, f"turn cap reached ({max_turns} model calls)"
    if tool_errors:
        return False, f"{tool_errors} step error(s)"
    failures = []
    checked = ["no errors"]
    if expect_contains is not None:
        if expect_contains in answer:
            checked.append(f'final answer contains "{expect_contains}"')
        else:
            failures.append(f'final answer does not contain "{expect_contains}"')
    if expect_file is not None:
        if os.path.isfile(expect_file):
            checked.append(f'file "{expect_file}" exists')
        else:
            failures.append(f'file "{expect_file}" does not exist')
    if failures:
        return False, "; ".join(failures)
    return True, "; ".join(checked)


def model_step(run_id: str, provider: str, model: str, name: str, prompt: str,
               state: RunState) -> str:
    if state.turns >= state.max_turns:
        raise TurnCapReached()
    state.turns += 1
    start = time.monotonic()
    text, tin, tout = PROVIDERS[provider](model, prompt)
    post(f"/api/runs/{run_id}/events", {
        "kind": "model", "name": name,
        "input": {"prompt": prompt}, "output": {"text": text},
        "latency_ms": int((time.monotonic() - start) * 1000),
        "tokens_in": tin, "tokens_out": tout,
    })
    state.answer = text
    return text


def tool_step(run_id: str, name: str, args: dict, state: RunState) -> dict:
    start = time.monotonic()
    error = None
    try:
        result = TOOLS[name](**args)
    except Exception as exc:  # report the failure as a step, keep going
        result, error = None, str(exc)
        state.tool_errors += 1
    post(f"/api/runs/{run_id}/events", {
        "kind": "tool", "name": name, "input": args, "output": result,
        "latency_ms": int((time.monotonic() - start) * 1000),
        **({"error": error} if error else {}),
    })
    return result or {}


def main(argv: list[str] | None = None) -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--task", default="Triage support ticket")
    p.add_argument("--provider", choices=sorted([*PROVIDERS, "anthropic", "openrouter"]), default="mock")
    p.add_argument("--model", default=None)
    p.add_argument("--run-id", default=None, metavar="ID",
                   help="attach to this existing run instead of creating one")
    p.add_argument("--expect-contains", metavar="TEXT",
                   help="the final answer must contain TEXT (case-sensitive)")
    p.add_argument("--expect-file", metavar="PATH", help="PATH must exist as a file when the run ends")
    p.add_argument("--max-turns", type=int, default=10, metavar="N",
                   help="maximum number of model calls (default 10)")
    p.add_argument("--max-run-tokens", type=int, default=50000, metavar="N",
                   help="anthropic and openrouter only: stop before a model call once input+output tokens reach N; "
                        "one call can overshoot (default 50000)")
    a = p.parse_args(argv)
    if a.max_turns < 1:
        p.error("--max-turns must be at least 1")
    if a.max_run_tokens < 1:
        p.error("--max-run-tokens must be at least 1")
    key = os.environ.get("ANTHROPIC_API_KEY", "")
    if a.provider == "anthropic" and not key:
        sys.exit("ANTHROPIC_API_KEY is not set; export it to use --provider anthropic")
    or_key = os.environ.get("OPENROUTER_API_KEY", "")
    if a.provider == "openrouter":
        if not or_key:
            sys.exit("OPENROUTER_API_KEY is not set; export it to use --provider openrouter")
        if not a.model:
            p.error("--model is required for --provider openrouter")
    a.model = (anthropic_provider.resolve_model(a.model) if a.provider == "anthropic"
               else a.model or "mock")

    if a.run_id:
        rid = a.run_id
    else:
        rid = post("/api/runs", {"task": a.task, "model": a.model, "source": "console"})["id"]
    print(f"run {rid} started")

    if a.provider in ("anthropic", "openrouter"):
        loop = anthropic_provider.run_loop if a.provider == "anthropic" else openrouter_provider.run_loop
        ok = loop(post, rid, a.task, a.model, key if a.provider == "anthropic" else or_key,
                  a.max_turns, a.max_run_tokens)
        post(f"/api/runs/{rid}/finish", {"status": "passed" if ok else "failed",
                                         "eval_result": "pass" if ok else "fail"})
        print(f"run {rid} finished")
        return

    state = RunState(a.max_turns)
    exc: BaseException | None = None
    try:
        script(rid, a, state)
    except TurnCapReached:
        state.capped = True
    except Exception as e:  # never leave the run "running"
        exc = e

    passed, reason = evaluate(exc, state.capped, a.max_turns, state.tool_errors, state.answer,
                              a.expect_contains, a.expect_file)
    post(f"/api/runs/{rid}/events", {
        "kind": "tool", "name": "eval_check", "latency_ms": 0,
        "input": {"expect_contains": a.expect_contains, "expect_file": a.expect_file,
                  "max_turns": a.max_turns},
        "output": {"passed": passed, "reason": reason},
        **({} if passed else {"error": reason}),
    })
    post(f"/api/runs/{rid}/finish",
         {"status": "passed", "eval_result": "pass"} if passed
         else {"status": "failed", "eval_result": "fail"})
    print(f"run {rid} {'passed' if passed else 'failed'}: {reason}")


def script(rid: str, a: argparse.Namespace, state: RunState) -> None:
    model_step(rid, a.provider, a.model, "Plan next step", f"Task: {a.task}. Which tool first?", state)
    tickets = tool_step(rid, "search_tickets", {"query": "login error"}, state)
    model_step(rid, a.provider, a.model, "Read results", f"Tickets: {json.dumps(tickets)}", state)
    customer = tool_step(rid, "get_customer", {"customer_id": "C-1042"}, state)
    tool_step(rid, "update_ticket", {"ticket_id": "T-77", "priority": "high"}, state)
    model_step(rid, a.provider, a.model, "Draft reply", f"Write a reply for {json.dumps(customer)}", state)


if __name__ == "__main__":
    main()
