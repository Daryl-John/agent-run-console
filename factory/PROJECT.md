# Project notes for the factory

The factory agents read the section that matches their job. Keep each short.

## Product
Agent Run Console: an open-source console for recording, replaying and comparing AI agent runs. Every model call and tool call becomes a step on a timeline. Runs come from three sources (`runs.source`): `console` (the built-in Python runner), `claude_code` (session hooks) and `codex`.

Stack: Go API (`net/http`, SSE, in-memory store by default or a Postgres store when `DATABASE_URL` is set) in `api/`; React + TypeScript + Vite UI in `web/`; Python runner in `runner/`; Postgres schema in `db/migrations/`; Terraform in `infra/terraform/`; Claude Code hook in `integrations/claude-code/`.

Built today:
- **API:** `net/http` with validation, an in-memory store, and an optional Postgres store selected by `DATABASE_URL`. When it is set, the API applies `db/migrations/*.sql` itself at start (`api/internal/migrate`).
- **Run detail screen:** timeline, step panel, Eval card, and a distinct row for recorded prompts.
- **Prompts screen:** create, rename, edit and delete saved prompts through `/api/prompts`. Planned: model picker and Run, live lanes, batch history.
- **Runner:** the mock and Ollama providers, plus `--provider anthropic` (a real tool-use loop, needs `ANTHROPIC_API_KEY`). A run passes or fails from a real check, so a failed tool step fails the run. The Anthropic provider has only been tested against a stubbed HTTP layer, never a live key. Also `--provider openrouter --model <id>` (same loop and caps, needs `OPENROUTER_API_KEY`), likewise tested only against stubbed HTTP.
- **Claude Code launch:** `claude-code` in `POST /api/launch` (off unless `CONSOLE_CLAUDE_CODE=1`, needs the launch token) spawns the local `claude` CLI in a per-run scratch dir; steps and cost come from its stream-json output. API only, no UI.
- **Claude Code hooks:** session start and end open and finish runs. Under `CONSOLE_LOG_IO=1` the hook also sends tool input and output after best-effort redaction, and records each user prompt as a `user_prompt` step.
- **Tests and CI:** Go, runner, hook and web (Vitest) tests run in the gate and in CI. CI also runs a Postgres service and a restart-persistence smoke test.

Planned, not built: the Compare and Evals screens (placeholders), other hosted model providers, Codex hooks (Codex launch is built), MCP, OpenTelemetry, AWS and Terraform resources, auth. Docs must say which is which. Out of scope: anything that runs agents on a user's real systems (approved exception: a local `claude` or `codex` run launched through `POST /api/launch`, off by default behind `CONSOLE_CLAUDE_CODE=1` or `CONSOLE_ENABLE_CODEX=1`, needing the launch token, and confined to a fresh scratch directory per run; `codex` runs with a `read-only` or `workspace-write` sandbox, never the bypass flag), and hosted multi-user features before auth exists.

## Security hot spots
- The claude launcher (`api/internal/launch/claude.go`): the argv (task only after `--`, never skip-permissions or Bash), the sandbox flags, settings isolation (`disableAllHooks`, outside the working dir), env stripping (launch token, `ANTHROPIC_API_KEY`), and scratch-dir cleanup and group kill on every end. Confinement is Claude Code's permission system, not an OS sandbox. A non-root service user finding the same CLI login is not verified.
- The ingest endpoints (`POST /api/runs`, `/events`, `/finish`) have no auth. Do not widen what they accept or expose them publicly without adding auth.
- `integrations/claude-code/*.py` (the hooks): by default only tool name, repo and branch are sent, plus the lifecycle calls: run creation (`session_start.py`) and the `{"status":"done"}` finish (`session_end.py`). Under `CONSOLE_LOG_IO=1` they also send tool input and output (`post_tool_use.py`) and the user prompt (`user_prompt_submit.py`), all passed through `redact.py`. Redaction is best-effort and its README lists what it misses; free-text prompts are the weakest case. The hooks must never block Claude Code (always exit 0, short timeouts) and `user_prompt_submit.py` must print nothing, because its stdout is added to Claude's context. The session-id cache file lives in a shared temp dir; check path safety and permissions.
- Codex launch (`api/internal/launch/codex.go`, `CONSOLE_ENABLE_CODEX=1`): spawns the local `codex` CLI from API input. Keep argv-only with the task after `--`, the sandbox enum server-side, no bypass flag, the scratch dir removal, the timeout with process-group kill, and the launch token required. Command output is stored on the run.
- Tool inputs and outputs can contain secrets and personal data. Check any change that stores, logs or displays them.
- SQL: the Postgres store (`api/internal/runs/pgstore.go`) and the migration runner (`api/internal/migrate`) are built: all queries must stay parameterized, and errors must never show the connection string or password.
- The runner's `ANTHROPIC_API_KEY` and `OPENROUTER_API_KEY` must never be printed, logged, or posted to the console API, including in error text.
- CORS and any new HTTP listener settings; request body size limits.
- `docker-compose.yml` credentials are local-only and must not be reused in Terraform or docs for any deployed setup.
- Never commit `.env*`, `*.tfstate` or API keys.

## UI conventions
Plain React + TypeScript with strict mode, in `web/src/`; no component library. Styles are in `web/src/styles.css`. API types and fetch helpers live in `web/src/api.ts`; screens are in `web/src/screens/`. Every screen needs loading, empty and error states.

## Users
Developers running coding agents (Claude Code, Codex, their own runners) on a laptop, and reviewers looking at the public demo. Most important: accuracy of what a run recorded, clarity of the timeline, and no surprises about what data leaves the machine.

## Always escalate
- The `runs.Store` interface or the Postgres migration and schema (`db/migrations/`).
- Anything that changes what the hook sends or when (privacy).
- Auth, CORS or network exposure of the API.
- Terraform resources, IAM, or anything that costs money.
- README or `docs/` claims about what is built.
- Dependency upgrades with breaking changes.
