"""Anthropic provider: a real tool-use loop over the demo tools in tools.py.

Standard library only. The API key is used in one place, send(), and goes only
to Anthropic in the x-api-key header.
"""

from __future__ import annotations

import json
import os
import time
import urllib.error
import urllib.request

from tools import TOOLS

DEFAULT_MODEL = "claude-sonnet-5-5"
API_URL = "https://api.anthropic.com/v1/messages"
ANTHROPIC_VERSION = "2023-06-01"
MAX_TOKENS_PER_REQUEST = 1024
HTTP_TIMEOUT_S = 120
SYSTEM_PROMPT = "You are a support agent. Work the task using the tools, then give a short final answer."


def _tool(name: str, description: str, **props: str) -> dict:
    return {
        "name": name,
        "description": description,
        "input_schema": {
            "type": "object",
            "properties": {k: {"type": "string", "description": v} for k, v in props.items()},
            "required": list(props),
        },
    }


TOOL_DEFS = [
    _tool("search_tickets", "Search support tickets by subject keywords.", query="Search words"),
    _tool("get_customer", "Look up a customer by id.", customer_id="Customer id, e.g. C-1042"),
    _tool("update_ticket", "Set the priority of a ticket.",
          ticket_id="Ticket id, e.g. T-77", priority="New priority, e.g. low, normal or high"),
]


def resolve_model(flag: str | None) -> str:
    return flag or os.environ.get("ANTHROPIC_MODEL") or DEFAULT_MODEL


def send(body: dict, api_key: str) -> dict:
    req = urllib.request.Request(
        API_URL,
        data=json.dumps(body).encode(),
        headers={
            "x-api-key": api_key,
            "anthropic-version": ANTHROPIC_VERSION,
            "content-type": "application/json",
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=HTTP_TIMEOUT_S) as res:
        return json.loads(res.read())


def _describe(exc: Exception) -> str:
    if isinstance(exc, urllib.error.HTTPError):
        msg = ""
        try:
            msg = json.loads(exc.read())["error"]["message"]
        except Exception:
            pass
        return f"Anthropic API error {exc.code}" + (f": {msg}" if msg else "")
    if isinstance(exc, urllib.error.URLError):
        return f"Anthropic API unreachable: {exc.reason}"
    if isinstance(exc, TimeoutError):
        return "Anthropic API timed out"
    return f"Malformed Anthropic response: {type(exc).__name__}"


def _run_tool(post, run_id: str, block: dict) -> dict:
    name, args, tool_id = block.get("name", "?"), block.get("input", {}), block.get("id")
    start = time.monotonic()
    result, error = None, None
    try:
        name, args, tool_id = block["name"], block["input"], block["id"]
        if name not in TOOLS:
            raise KeyError(f"unknown tool {name}")
        result = TOOLS[name](**args)
    except Exception as exc:  # tool failures go back to the model, not up the stack
        error = f"{type(exc).__name__}: {exc}"
    post(f"/api/runs/{run_id}/events", {
        "kind": "tool", "name": name, "input": args, "output": result,
        "latency_ms": int((time.monotonic() - start) * 1000),
        **({"error": error} if error else {}),
    })
    if error:
        return {"type": "tool_result", "tool_use_id": tool_id, "content": error, "is_error": True}
    return {"type": "tool_result", "tool_use_id": tool_id, "content": json.dumps(result)}


def run_loop(post, run_id: str, task: str, model: str, api_key: str,
             max_turns: int, max_run_tokens: int) -> bool:
    """Run the loop and post every step. Returns True if the run passed."""
    path = f"/api/runs/{run_id}/events"
    messages = [{"role": "user", "content": task}]
    turns = tokens = 0
    while True:
        for label, used, cap in (("Turn", turns, max_turns), ("Token", tokens, max_run_tokens)):
            if used >= cap:
                post(path, {"kind": "model", "name": f"{label} cap reached",
                            "error": f"{label.lower()} cap reached: {used} of {cap}"})
                return False
        turns += 1
        body = {"model": model, "max_tokens": MAX_TOKENS_PER_REQUEST, "system": SYSTEM_PROMPT,
                "messages": messages, "tools": TOOL_DEFS}
        name = f"Model call {turns}"
        start = time.monotonic()
        try:
            resp = send(body, api_key)
            content, stop = resp["content"], resp["stop_reason"]
            tin, tout = resp["usage"]["input_tokens"], resp["usage"]["output_tokens"]
        except Exception as exc:
            post(path, {"kind": "model", "name": name, "input": body,
                        "latency_ms": int((time.monotonic() - start) * 1000),
                        "error": _describe(exc)})
            return False
        tokens += tin + tout
        step = {"kind": "model", "name": name, "input": body,
                "output": {"content": content, "stop_reason": stop},
                "latency_ms": int((time.monotonic() - start) * 1000),
                "tokens_in": tin, "tokens_out": tout}
        if stop not in ("tool_use", "end_turn"):
            step["error"] = f"stopped with stop_reason {stop}"
        post(path, step)
        if stop == "end_turn":
            return True
        if stop != "tool_use":
            return False
        # messages is shared with the posted body; copy so later appends don't alter it
        messages = [*messages, {"role": "assistant", "content": content}]
        results = [_run_tool(post, run_id, b) for b in content if b.get("type") == "tool_use"]
        messages.append({"role": "user", "content": results})
