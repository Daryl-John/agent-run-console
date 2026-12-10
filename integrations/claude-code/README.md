# Claude Code integration

## Hook (works today)

Add this to `.claude/settings.json` in a repo (or `~/.claude/settings.json` for every repo), with the path pointing at your clone:

```json
{
  "hooks": {
    "PostToolUse": [
      {
        "matcher": ".*",
        "hooks": [
          { "type": "command", "command": "python3 /path/to/agent-run-console/integrations/claude-code/post_tool_use.py" }
        ]
      }
    ]
  }
}
```

Each Claude Code session becomes a run with source `claude_code`, tagged with the repo and branch. Tool inputs and outputs are only sent if you set `CONSOLE_LOG_IO=1`. Set `CONSOLE_API` if the console isn't on `localhost:8080`.

## OpenTelemetry (roadmap step 5)

Claude Code can export events and traces over OpenTelemetry. The plan is an OTLP receiver in front of the API that maps sessions to runs and tool spans to steps, so the hook becomes optional. See Anthropic's [monitoring docs](https://code.claude.com/docs/en/monitoring-usage).

## Codex

Codex supports lifecycle hooks (`hooks.json`) and OpenTelemetry export, configured in `~/.codex/config.toml`. The same two routes apply. See OpenAI's [advanced configuration docs](https://developers.openai.com/codex/config-advanced).
