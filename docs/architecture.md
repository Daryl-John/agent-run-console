# Architecture

## Components

| Component | Tech | Status | Job |
| --- | --- | --- | --- |
| UI | React, TypeScript, Vite | built (Run detail); Compare and Evals are planned placeholders | Run list, timeline, step inspector |
| API | Go (`net/http`) | built; in-memory store by default, Postgres when `DATABASE_URL` is set | Store prompts, batches, runs and steps, ingest events, stream them to the UI over SSE |
| Database | Postgres | built for prompts, batches, runs and steps, used when `DATABASE_URL` is set | Prompts, batches, runs and steps today. Eval cases and results are planned |
| Runner | Python | built (`mock`, `ollama`, `anthropic` and `openrouter`) | Runs a scripted loop (`mock`, `ollama`) or a model-driven tool loop (`anthropic`, `openrouter`) over local demo tools, posting each step as an event |
| MCP proxy | Python | planned | Sit in front of any MCP server and record every tool call |
| Infra | Terraform, AWS | planned | Scaffold with no resources. Planned: ECS Fargate (API, runner), RDS Postgres, S3 + CloudFront (UI) |

## Storage

The API persists prompts, batches, runs and steps to Postgres when `DATABASE_URL` is set, applying pending migrations from `db/migrations` at start, and otherwise keeps them in memory. SSE fan-out is in-process, so running multiple API instances is not supported (cross-process fan-out is planned).

## How a run flows

1. A run starts when the runner or the Claude Code hook creates it (`POST /api/runs`), or when a caller on the same machine calls `POST /api/launch`. Launch creates one run per model, records them on one batch, and starts `runner/runner.py --run-id <id>` once per run, so the runner attaches to the run instead of creating its own. A `claude-code` run's steps come from the CLI's stream-json output, parsed by the API, not from `runner.py`. The Prompts screen calls it: a saved prompt has a Run panel with a model picker fed by `GET /api/models` (default `mock`, up to 4; free-text entry if the list cannot load), a Sandbox selector shown only when `claude-code` or `codex` is chosen (`read-only` default), and a Run button. With `CONSOLE_ENABLE_CODEX=1`, a `codex` model starts the local `codex exec --json` instead: the API creates the run with source `codex`, parses Codex's JSONL stdout itself like the `claude-code` path, and appends command, message and token-usage steps, then finishes the run as `done` or `failed` (a failed run ends with a `codex_exit` step).
2. The runner works through the task. After each model call or tool call it posts a step (`POST /api/runs/{id}/events`).
3. The API saves the step (in Postgres when `DATABASE_URL` is set, otherwise in memory) and pushes it to every browser watching that run (`GET /api/runs/{id}/stream`, Server-Sent Events).
4. When the run ends, the runner reports its own status and eval result (`POST /api/runs/{id}/finish`). The runner decides the result: it fails the run if an exception ended it early, the turn cap (`--max-turns`) was reached, any tool step errored, or an `--expect-contains` / `--expect-file` expectation does not hold. Otherwise it passes. It posts the reason as a last `eval_check` step (with `error` set on failure), then finishes with `passed`/`pass` or `failed`/`fail`. Eval suites and the Evals screen are planned.

## Model list endpoint

`GET /api/models` returns a top-level JSON array of `{name, provider, enabled}`: `mock`, each `ollama:<name>` and `openrouter:<id>` from the config, `claude-code` and `codex`. `enabled` is true exactly when a launch would accept the name (openrouter needs `OPENROUTER_API_KEY`, `claude-code` needs `CONSOLE_CLAUDE_CODE=1`, `codex` needs `CONSOLE_ENABLE_CODEX=1`). It needs no launch token, has no loopback or `Host` check, and never returns keys, tokens, binary paths or env values. `enabled` ignores the launch token, so a model can show as enabled and still be refused with 403. `mock:<label>` is not listed.

## Launch endpoint security

`POST /api/launch` starts processes on the host from an API with no general authentication, so it is restricted:

- Loopback callers only. The handler checks the connection's peer address, not `X-Forwarded-For`, and answers 403 to anything else.
- The `Host` header must be `localhost`, `127.0.0.1` or `[::1]` (any numeric port, case-insensitive), or the handler answers 403. It reads no forwarding headers (`X-Forwarded-Host`, `Forwarded`, `X-Forwarded-For`). This blocks DNS rebinding. The allowlist applies only to `/api/launch`; the rest of the API does not check `Host` (planned).
- The body must have `Content-Type: application/json` (415 otherwise), which stops a cross-site form POST from a browser on the same machine.
- The `X-Launch-Token` header must equal the `CONSOLE_LAUNCH_TOKEN` env var, compared in constant time, or the handler answers 403 with a fixed message and creates nothing. If the variable is unset, the API generates a random token it never prints; then mock and ollama launches work without a header and any other provider is refused with 403 (default-deny). The Vite dev proxy adds the header to `/api/launch` from the same variable, so UI code never holds the token. Runner children do not inherit it, and only `openrouter` runner children keep `OPENROUTER_API_KEY` (`mock` and `ollama` children drop it). The token is never logged or returned.
- Models are an allowlist: `mock`, `mock:<label>` and `ollama:<name>`, where `<name>` is in the `CONSOLE_OLLAMA_MODELS` env var (comma-separated), and `openrouter:<model>`, where `<model>` is in `CONSOLE_OPENROUTER_MODELS` (comma-separated, empty by default). `openrouter:` models are also 400 while `OPENROUTER_API_KEY` is empty. `claude-code` is accepted only while `CONSOLE_CLAUDE_CODE=1`, `codex` only while `CONSOLE_ENABLE_CODEX=1`, and (like every provider except mock and ollama) needs the launch token. Anything else is 400, and nothing is created.
- `codex` is off unless the API starts with `CONSOLE_ENABLE_CODEX=1` (exactly `1`); otherwise it is 400 and nothing is created. It still needs the launch token. The optional `sandbox` body field must be `read-only` (default) or `workspace-write`, else 400. The API never passes `--dangerously-bypass-approvals-and-sandbox` or any other approval or sandbox override.
- Codex is spawned with argv only and no shell: `codex exec --json --ephemeral --skip-git-repo-check --sandbox <mode> -C <dir> -- <task>`, so the task is one entry after `--`. Stdin is closed, stderr is discarded, and its environment drops `CONSOLE_LAUNCH_TOKEN`, `OPENAI_API_KEY`, `CODEX_ACCESS_TOKEN`, `CODEX_API_KEY` and `OPENROUTER_API_KEY`, so the CLI uses the machine's ChatGPT login. `<dir>` is a fresh `0700` temp dir per run, removed when the process ends (success, failure, timeout or shutdown). A run has a 10 minute timeout; on expiry, and on shutdown, the whole process group gets SIGTERM, then SIGKILL after 5 s.
- Caps: at most 4 models per launch (400) and 8 runner processes at once (429, nothing created; launches are rejected, not queued).
- No shell. The API runs `python3 ../runner/runner.py` with `exec.Command` and each value as its own argument (`--task=<text>`), so task text is never interpreted. `claude-code` runs the `claude` CLI the same way: argv only, `--` before the task (the tool flags are variadic), stdin closed, stdout read by the API, stderr discarded. Its environment drops `CONSOLE_LAUNCH_TOKEN`, `ANTHROPIC_API_KEY` and `OPENROUTER_API_KEY`, so the CLI uses the machine's login.
- `claude-code` runs in a fresh scratch directory per run, made by the API and holding an empty `work/` directory (the working directory) and a `settings.json` of `{"disableAllHooks":true}` outside it, so the Claude Code hook cannot create a duplicate run. The argv always has `--restricted --strict-mcp-config --permission-prompts none`. `sandbox` `read-only` (the default) adds `--permission-mode dontAsk --tools Read,Glob,Grep --allowedTools Read,Glob,Grep`; `workspace-write` adds `--permission-mode acceptEdits` and the same lists plus `Edit,Write`. No Bash, web or MCP tools, and `--dangerously-skip-permissions` is never passed. A run is killed (whole process group) after 10 minutes. On shutdown the API signals each `claude-code` process group, SIGTERM then SIGKILL after 5 s, and the scratch directory is removed when the process ends, on every outcome. Confinement relies on Claude Code's own permission system and `--restricted`, not on an OS sandbox.
- On SIGINT or SIGTERM the API sends SIGTERM to every child it started, SIGKILL after 5 s, and marks runs that were still running as failed. A child that exits or fails to start while its run is running also marks it failed.

The rest of the API has no auth, and the API must not be exposed beyond the local machine.

## Model providers

The runner talks to one interface with several implementations:

- `mock`: scripted replies, for tests and demos with no keys (built)
- `ollama`: a local model on the laptop (built)
- `anthropic`: a hosted model that picks the tools itself in a loop capped by `--max-turns` and `--max-run-tokens` (built; needs `ANTHROPIC_API_KEY`)
- `openrouter`: a hosted model through OpenRouter that picks the tools itself, with the same caps (built; needs `OPENROUTER_API_KEY`)

Planned: the public demo uses hosted models, so it works when the laptop is off.

## Claude Code and Codex

- **Hooks (built):** Claude Code `SessionStart`, `UserPromptSubmit`, `PostToolUse` and `SessionEnd` hooks (see `integrations/claude-code`) open the run, post each tool call with repo and branch tags, and finish the run as `done`. With `CONSOLE_LOG_IO=1`, `UserPromptSubmit` posts each prompt as a `user_prompt` model step.
- **OpenTelemetry (planned):** the API, or a Collector in front of it, would map sessions to runs and tool spans to steps.
- **Codex launch (built):** `POST /api/launch` with the `codex` model (`CONSOLE_ENABLE_CODEX=1`) runs `codex exec --json` and records its commands, messages and token usage as steps.
- **Codex (planned):** Codex lifecycle hooks and OpenTelemetry export.
- **MCP server (planned):** the console registered as an MCP server, so an agent can ask it for recent or failed runs.

## Cost control

Planned, and it applies to the AWS setup: one small Fargate task, a small Postgres instance, and `terraform destroy` when not demoing.
