#!/bin/sh
# Test stand-in for the codex CLI. Behaviour comes from env vars:
# FAKE_CODEX_ARGV, _CWD, _PID: files to record argv (NUL separated), cwd and pid.
# FAKE_CODEX_FIXTURE: JSONL file to print. FAKE_CODEX_EXIT: exit status.
# FAKE_CODEX_SLEEP: sleep in the background and wait, so there is a grandchild.
[ -n "$FAKE_CODEX_ARGV" ] && printf '%s\0' "$@" > "$FAKE_CODEX_ARGV"
[ -n "$FAKE_CODEX_CWD" ] && pwd > "$FAKE_CODEX_CWD"
[ -n "$FAKE_CODEX_PID" ] && echo $$ > "$FAKE_CODEX_PID"
[ -n "$FAKE_CODEX_FIXTURE" ] && cat "$FAKE_CODEX_FIXTURE"
if [ -n "$FAKE_CODEX_SLEEP" ]; then
  sleep 60 &
  wait
fi
exit "${FAKE_CODEX_EXIT:-0}"
