#!/usr/bin/env python3
"""Agent runner: works a task and posts every model call and tool call to the API.

Scaffold version: the tool sequence is scripted, and the model is called for the
planning and drafting steps. A real tool-calling loop (the model picks the tools,
through MCP) replaces the script in roadmap step 3.

Standard library only, so it runs anywhere:
    python3 runner/runner.py --task "Triage support ticket" --provider mock
    python3 runner/runner.py --provider ollama --model <name>
    ANTHROPIC_API_KEY=... python3 runner/runner.py --provider anthropic
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import time
import urllib.request

import anthropic_provider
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
# "anthropic" runs its own tool loop (anthropic_provider.py). Planned: "openai" (hosted models for the public demo).


# --- the run -----------------------------------------------------------------

def model_step(run_id: str, provider: str, model: str, name: str, prompt: str) -> str:
    start = time.monotonic()
    text, tin, tout = PROVIDERS[provider](model, prompt)
    post(f"/api/runs/{run_id}/events", {
        "kind": "model", "name": name,
        "input": {"prompt": prompt}, "output": {"text": text},
        "latency_ms": int((time.monotonic() - start) * 1000),
        "tokens_in": tin, "tokens_out": tout,
    })
    return text


def tool_step(run_id: str, name: str, args: dict) -> dict:
    start = time.monotonic()
    error = None
    try:
        result = TOOLS[name](**args)
    except Exception as exc:  # report the failure as a step, keep going
        result, error = None, str(exc)
    post(f"/api/runs/{run_id}/events", {
        "kind": "tool", "name": name, "input": args, "output": result,
        "latency_ms": int((time.monotonic() - start) * 1000),
        **({"error": error} if error else {}),
    })
    return result or {}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--task", default="Triage support ticket")
    p.add_argument("--provider", choices=sorted([*PROVIDERS, "anthropic"]), default="mock")
    p.add_argument("--model", default=None)
    p.add_argument("--max-turns", type=int, default=10,
                   help="maximum number of model calls (anthropic only; default: %(default)s)")
    p.add_argument("--max-run-tokens", type=int, default=50000,
                   help="stop before a model call once input+output tokens reach this; one call can "
                        "overshoot (anthropic only; default: %(default)s)")
    a = p.parse_args()
    if a.max_turns < 1 or a.max_run_tokens < 1:
        p.error("--max-turns and --max-run-tokens must be at least 1")
    key = os.environ.get("ANTHROPIC_API_KEY", "")
    if a.provider == "anthropic" and not key:
        sys.exit("ANTHROPIC_API_KEY is not set; export it to use --provider anthropic")
    a.model = (anthropic_provider.resolve_model(a.model) if a.provider == "anthropic"
               else a.model or "mock")

    run = post("/api/runs", {"task": a.task, "model": a.model, "source": "console"})
    rid = run["id"]
    print(f"run {rid} started")

    if a.provider == "anthropic":
        ok = anthropic_provider.run_loop(post, rid, a.task, a.model, key, a.max_turns, a.max_run_tokens)
        post(f"/api/runs/{rid}/finish", {"status": "passed" if ok else "failed",
                                         "eval_result": "pass" if ok else "fail"})
        print(f"run {rid} finished")
        return

    model_step(rid, a.provider, a.model, "Plan next step", f"Task: {a.task}. Which tool first?")
    tickets = tool_step(rid, "search_tickets", {"query": "login error"})
    model_step(rid, a.provider, a.model, "Read results", f"Tickets: {json.dumps(tickets)}")
    customer = tool_step(rid, "get_customer", {"customer_id": "C-1042"})
    tool_step(rid, "update_ticket", {"ticket_id": "T-77", "priority": "high"})
    model_step(rid, a.provider, a.model, "Draft reply", f"Write a reply for {json.dumps(customer)}")

    post(f"/api/runs/{rid}/finish", {"status": "passed", "eval_result": "pass"})
    print(f"run {rid} finished")


if __name__ == "__main__":
    main()
