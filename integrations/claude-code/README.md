# Claude Code integration

## Hook (works today)

Add this to `.claude/settings.json` in a repo (or `~/.claude/settings.json` for every repo), with the path pointing at your clone:

```json
{
  "hooks": {
    "SessionStart": [
      { "hooks": [{ "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/session_start.py" }] }
    ],
    "PostToolUse": [
      {
        "matcher": ".*",
        "hooks": [
          { "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/post_tool_use.py" }
        ]
      }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/session_end.py" }] }
    ]
  }
}
```

What each hook sends, and when:

- `SessionStart` (`session_start.py`): `POST /api/runs` with task, model, source, repo and branch, unless the session already has a cached run (resume, compact). Nothing else.
- `PostToolUse` (`post_tool_use.py`): one step per tool call (tool name; inputs and outputs only with `CONSOLE_LOG_IO=1`). If the session has no run yet, for example without the SessionStart hook, the first tool call creates it.
- `SessionEnd` (`session_end.py`): `POST /api/runs/{id}/finish` with `{"status":"done"}`, once, then the cache file is removed. Every end reason (`clear`, `logout`, `prompt_input_exit`, `other`) becomes `done`, because the payload carries no pass or fail signal. A resumed session starts a new run. With no cached run nothing is sent, and a 404 or 409 is ignored.

The session id, `cwd`, start source, end reason and transcript path are never sent.

Each Claude Code session becomes a run with source `claude_code`, tagged with the repo and branch. Tool inputs and outputs are only sent if you set `CONSOLE_LOG_IO=1`. Set `CONSOLE_API` if the console isn't on `localhost:8080`.

### Reliability

- The hook always exits 0 and prints nothing, even on bad input or when the console is down, so it never blocks Claude Code.
- If the console has forgotten the cached run (for example after an API restart), the hook creates a new run, updates the cache and retries the event once. Any other failure is ignored.
- The run id is cached in `arc-claude-<uid>/<session>.id` under the temp dir. The directory is created with mode 0700 and refused if it is a symlink or not yours. Files are written with mode 0600 through a temp file and `os.replace`, and symlinks are never followed.
- `latency_ms` is always 0 because the PostToolUse payload carries no timing data.
- `Stop` and `PostToolUseFailure` are not handled. `Stop` fires after every reply, so it does not end the run.

Test the hooks against a stub API (standard library only):

```bash
python3 -m unittest discover -s integrations/claude-code -p 'test_*.py' -v
# or one file:
python3 integrations/claude-code/test_session_start.py
python3 integrations/claude-code/test_session_end.py
```

## OpenTelemetry (roadmap step 5)

Claude Code can export events and traces over OpenTelemetry. The plan is an OTLP receiver in front of the API that maps sessions to runs and tool spans to steps, so the hook becomes optional. See Anthropic's [monitoring docs](https://code.claude.com/docs/en/monitoring-usage).

## Codex

Codex supports lifecycle hooks (`hooks.json`) and OpenTelemetry export, configured in `~/.codex/config.toml`. The same two routes apply. See OpenAI's [advanced configuration docs](https://developers.openai.com/codex/config-advanced).
