# Project notes for the factory

The factory agents read the section that matches their job. Keep each short.

## Product
Agent Run Console: an open-source console for recording, replaying and comparing AI agent runs. Every model call and tool call becomes a step on a timeline. Runs come from three sources (`runs.source`): `console` (the built-in Python runner), `claude_code` (session hooks) and `codex`.

Stack: Go API (`net/http`, SSE, in-memory store by default or a Postgres store when `DATABASE_URL` is set) in `api/`; React + TypeScript + Vite UI in `web/`; Python runner in `runner/`; Postgres schema in `db/migrations/`; Terraform in `infra/terraform/`; Claude Code hook in `integrations/claude-code/`.

Built today: the API (with an optional Postgres store, selected by `DATABASE_URL`), the Run detail screen, the runner (mock and Ollama) and the Claude Code hook. Compare, Evals, AWS, MCP, OpenTelemetry, Codex and hosted model providers are planned, not built. Docs must say which is which. Out of scope: anything that runs agents on a user's real systems, and hosted multi-user features before auth exists.

## Security hot spots
- The ingest endpoints (`POST /api/runs`, `/events`, `/finish`) have no auth. Do not widen what they accept or expose them publicly without adding auth.
- `integrations/claude-code/*.py` (the hooks): nothing may be sent beyond tool name, repo and branch unless `CONSOLE_LOG_IO=1`. The only other calls are the lifecycle ones: run creation (`session_start.py`) and the `{"status":"done"}` finish (`session_end.py`). It must never block Claude Code (always exit 0, short timeouts). The session-id cache file lives in a shared temp dir; check path safety and permissions.
- Tool inputs and outputs can contain secrets and personal data. Check any change that stores, logs or displays them.
- SQL: the Postgres store (`api/internal/runs/pgstore.go`) is built: all queries must stay parameterized.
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
