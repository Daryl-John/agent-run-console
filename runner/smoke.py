#!/usr/bin/env python3
"""Restart smoke test: run the mock runner against the API on Postgres, restart the API, and
check that the run's status, eval result and steps, and a saved prompt, are the same before and
after the restart, whether the run passed or failed. Needs DATABASE_URL and Go. Standard library only.

The script never prints DATABASE_URL. The API does not log it either.
"""
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


class Fail(Exception):
    pass


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def start_api(binary, port, logpath):
    env = dict(os.environ, ADDR=f"127.0.0.1:{port}")
    with open(logpath, "ab") as log:
        return subprocess.Popen([binary], env=env, cwd=os.path.join(ROOT, "api"), stdout=log, stderr=subprocess.STDOUT)


def stop_api(proc):
    if proc is None or proc.poll() is not None:
        return
    proc.terminate()
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait()


def http_get(url):
    with urllib.request.urlopen(url, timeout=5) as r:
        return r.read().decode()


def wait_healthy(proc, base, timeout=30):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            raise Fail("API exited before it became healthy")
        try:
            if http_get(base + "/healthz").strip() == "ok":
                return
        except (urllib.error.URLError, OSError):
            pass
        time.sleep(0.2)
    raise Fail(f"API not healthy after {timeout}s")


def fetch_run(base, run_id):
    try:
        return json.loads(http_get(f"{base}/api/runs/{run_id}"))
    except urllib.error.HTTPError as e:
        raise Fail(f"GET run {run_id} returned HTTP {e.code}")


def step_error(step):
    return step.get("error") or ""


def check_finished(run):
    if run.get("status") not in ("passed", "failed"):
        raise Fail(f"run did not finish: status is {run.get('status')!r}")
    if not run.get("eval_result"):
        raise Fail("run did not finish: eval_result is empty")


def diff_runs(before, after):
    """Return a message naming the first field that differs between two runs, or None."""
    for field in ("id", "status", "eval_result"):
        if before.get(field) != after.get(field):
            return f"{field} before={before.get(field)!r} after={after.get(field)!r}"
    bs = before.get("steps") or []
    as_ = after.get("steps") or []
    if len(bs) != len(as_):
        return f"step count before={len(bs)!r} after={len(as_)!r}"
    for i, (b, a) in enumerate(zip(bs, as_)):
        for field in ("seq", "kind", "name"):
            if b.get(field) != a.get(field):
                return f"step {i} {field} before={b.get(field)!r} after={a.get(field)!r}"
        if step_error(b) != step_error(a):
            return f"step {i} error before={step_error(b)!r} after={step_error(a)!r}"
    return None


PROMPT_BODY = {"name": "smoke prompt", "task": "Check that prompts survive a restart"}


def post_prompt(base):
    req = urllib.request.Request(base + "/api/prompts", data=json.dumps(PROMPT_BODY).encode(),
                                 headers={"Content-Type": "application/json"}, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=5) as r:
            return json.loads(r.read().decode())
    except urllib.error.HTTPError as e:
        raise Fail(f"POST prompt returned HTTP {e.code}")


def fetch_prompt(base, prompt_id):
    try:
        return json.loads(http_get(f"{base}/api/prompts/{prompt_id}"))
    except urllib.error.HTTPError as e:
        raise Fail(f"GET prompt {prompt_id} returned HTTP {e.code}")


def diff_prompts(before, after):
    """Return a message naming the first field that differs between two prompts, or None."""
    for field in ("id", "name", "task", "created_at", "updated_at"):
        if before.get(field) != after.get(field):
            return f"prompt {field} before={before.get(field)!r} after={after.get(field)!r}"
    return None


def main():
    if not os.environ.get("DATABASE_URL"):
        raise Fail("DATABASE_URL is not set")
    tmp = tempfile.mkdtemp(prefix="smoke-")
    proc = None
    logpath = os.path.join(tmp, "api.log")
    try:
        binary = os.path.join(tmp, "api")
        build = subprocess.run(["go", "build", "-o", binary, "./cmd/api"], cwd=os.path.join(ROOT, "api"),
                               capture_output=True, text=True)
        if build.returncode != 0:
            raise Fail("go build failed: " + build.stderr.strip())
        port = free_port()
        base = f"http://127.0.0.1:{port}"
        proc = start_api(binary, port, logpath)
        wait_healthy(proc, base)

        res = subprocess.run([sys.executable, os.path.join(ROOT, "runner", "runner.py"), "--provider", "mock"],
                             env=dict(os.environ, CONSOLE_API=base), capture_output=True, text=True, timeout=120)
        if res.returncode != 0:
            raise Fail(f"runner exited {res.returncode}: {res.stderr.strip()}")
        m = re.search(r"run (\S+) started", res.stdout)
        if not m:
            raise Fail("runner did not print 'run <id> started'")
        run_id = m.group(1)

        prompt = post_prompt(base)
        before = fetch_run(base, run_id)
        check_finished(before)
        seqs = [s.get("seq") for s in before.get("steps") or []]
        if not seqs:
            raise Fail("run has no steps")
        if any(b <= a for a, b in zip(seqs, seqs[1:])):
            raise Fail(f"step seq values are not strictly increasing: {seqs}")

        stop_api(proc)
        proc = start_api(binary, port, logpath)
        wait_healthy(proc, base)

        after = fetch_run(base, run_id)
        diff = diff_runs(before, after)
        if diff:
            raise Fail(diff)
        diff = diff_prompts(prompt, fetch_prompt(base, prompt.get("id")))
        if diff:
            raise Fail(diff)
        print(f"smoke ok: run {run_id} ({before['status']}, {len(seqs)} steps) and prompt {prompt['id']} survived an API restart")
    except Fail:
        if os.path.exists(logpath):
            with open(logpath, errors="replace") as f:
                sys.stderr.write("--- API log ---\n" + f.read())
        raise
    finally:
        stop_api(proc)
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    try:
        main()
    except Fail as e:
        print(f"smoke FAILED: {e}", file=sys.stderr)
        sys.exit(1)
    except subprocess.TimeoutExpired:
        print("smoke FAILED: runner timed out", file=sys.stderr)
        sys.exit(1)
