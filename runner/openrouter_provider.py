"""OpenRouter provider: the same tool-use loop as anthropic_provider, over OpenRouter's
OpenAI-compatible chat completions API.

Standard library only. The API key is used in one place, send(), and goes only
to OpenRouter in the Authorization header.
"""

from __future__ import annotations

import json
import time
import urllib.error
import urllib.request

from anthropic_provider import HTTP_TIMEOUT_S, MAX_TOKENS_PER_REQUEST, SYSTEM_PROMPT, TOOL_DEFS
from tools import TOOLS

API_URL = "https://openrouter.ai/api/v1/chat/completions"

TOOL_SPECS = [
    {"type": "function",
     "function": {"name": t["name"], "description": t["description"], "parameters": t["input_schema"]}}
    for t in TOOL_DEFS
]


def send(body: dict, api_key: str) -> dict:
    req = urllib.request.Request(
        API_URL,
        data=json.dumps(body).encode(),
        headers={
            "Authorization": f"Bearer {api_key}",
            "Content-Type": "application/json",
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
        return f"OpenRouter API error {exc.code}" + (f": {msg}" if msg else "")
    if isinstance(exc, urllib.error.URLError):
        return f"OpenRouter API unreachable: {exc.reason}"
    if isinstance(exc, TimeoutError):
        return "OpenRouter API timed out"
    return f"Malformed OpenRouter response: {type(exc).__name__}"


def _run_tool(post, run_id: str, call: dict, api_key: str) -> dict:
    name, args, call_id = "?", {}, call.get("id")
    start = time.monotonic()
    result, error = None, None
    try:
        name, call_id = call["function"]["name"], call["id"]
        args = json.loads(call["function"]["arguments"])
        if name not in TOOLS:
            raise KeyError(f"unknown tool {name}")
        result = TOOLS[name](**args)
    except Exception as exc:  # tool failures go back to the model, not up the stack
        error = f"{type(exc).__name__}: {exc}".replace(api_key, "[redacted]")
    post(f"/api/runs/{run_id}/events", {
        "kind": "tool", "name": name, "input": args, "output": result,
        "latency_ms": int((time.monotonic() - start) * 1000),
        **({"error": error} if error else {}),
    })
    return {"role": "tool", "tool_call_id": call_id, "content": error if error else json.dumps(result)}


def run_loop(post, run_id: str, task: str, model: str, api_key: str,
             max_turns: int, max_run_tokens: int) -> bool:
    """Run the loop and post every step. Returns True if the run passed."""
    path = f"/api/runs/{run_id}/events"
    messages = [{"role": "system", "content": SYSTEM_PROMPT}, {"role": "user", "content": task}]
    turns = tokens = 0
    while True:
        for label, used, cap in (("Turn", turns, max_turns), ("Token", tokens, max_run_tokens)):
            if used >= cap:
                post(path, {"kind": "model", "name": f"{label} cap reached",
                            "error": f"{label.lower()} cap reached: {used} of {cap}"})
                return False
        turns += 1
        body = {"model": model, "max_tokens": MAX_TOKENS_PER_REQUEST,
                "messages": messages, "tools": TOOL_SPECS}
        name = f"Model call {turns}"
        start = time.monotonic()
        try:
            resp = send(body, api_key)
            choice = resp["choices"][0]
            message, finish = choice["message"], choice["finish_reason"]
            tin, tout = resp["usage"]["prompt_tokens"], resp["usage"]["completion_tokens"]
            calls = message["tool_calls"] if finish == "tool_calls" else []
        except Exception as exc:
            post(path, {"kind": "model", "name": name, "input": body,
                        "latency_ms": int((time.monotonic() - start) * 1000),
                        "error": _describe(exc).replace(api_key, "[redacted]")})
            return False
        tokens += tin + tout
        step = {"kind": "model", "name": name, "input": body,
                "output": {"message": message, "finish_reason": finish},
                "latency_ms": int((time.monotonic() - start) * 1000),
                "tokens_in": tin, "tokens_out": tout}
        if finish not in ("tool_calls", "stop"):
            step["error"] = f"stopped with finish_reason {finish}"
        post(path, step)
        if finish == "stop":
            return True
        if finish != "tool_calls":
            return False
        # messages is shared with the posted body; copy so later appends don't alter it
        messages = [*messages, message]
        messages.extend(_run_tool(post, run_id, c, api_key) for c in calls)
