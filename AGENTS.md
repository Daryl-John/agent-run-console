# AGENTS.md

Guide for coding agents and contributors. Read `factory/PROJECT.md` for what is built, what is planned, and what must always be escalated to a human.

## Layout

```
api/            Go API (net/http, in-memory store, SSE)   module: github.com/Daryl-John/agent-run-console/api
web/            React + TypeScript + Vite UI
runner/         Python demo runner and tools (standard library only)
integrations/   Claude Code PostToolUse hook (standard library only)
db/migrations/  Postgres schema (not used by the API yet)
infra/          Terraform scaffold (no resources yet)
docs/           Architecture, data model, screens
factory/        Factory config; checks.sh is the gate
```

## Fresh checkout

Requirements: Go 1.22+, Node 20+, Python 3.11+. Docker is optional and not used by the API yet.

```bash
(cd api && go vet ./... && go test -race -count=1 ./...)
(cd web && npm ci && npm run build)
python3 -m py_compile runner/*.py integrations/claude-code/*.py
python3 -m unittest discover -s integrations/claude-code -p 'test_*.py'
```

`factory/checks.sh` runs all of the above. Run it before pushing.

Use `npm ci`, not `npm install`: the lockfile is committed. A fresh git worktree has no `web/node_modules`, so install there first.

## Run it locally

```bash
# API on :8080 (override with ADDR=:18080). Runs live in memory and vanish on restart.
cd api && go run ./cmd/api

# UI on :5173. Vite proxies /api to localhost:8080.
cd web && npm run dev

# Demo run with the mock model, no keys needed. CONSOLE_API sets the API address.
python3 runner/runner.py --task "Triage support ticket" --provider mock
```

If you run the API on another port, set `CONSOLE_API=http://localhost:<port>` for the runner and hook. The UI's proxy target is fixed at 8080 in `web/vite.config.ts`.

When you start a server to test something, use the port the factory gave you, and stop it by its pid when you are done. Never use broad `pkill` patterns.

## Conventions

- **API:** handlers in `api/internal/httpapi`, store in `api/internal/runs`. Validate input in the handler or store and return 400 for bad input (validation errors wrap `runs.ErrInvalid`), 404 for a missing run, 409 for finishing an already finished run, 413 for a body over 1 MiB, 500 for anything else. Any new `Store` method needs a test. Keep the `Store` interface Postgres-ready: do not add methods that only make sense in memory.
- **Tests:** Go tests use `httptest`; run with `-race`. Python has standard-library `unittest` tests for the hook in `integrations/claude-code/test_post_tool_use.py` (run with the discover command above, or `python3 integrations/claude-code/test_post_tool_use.py`); web tests are planned. Add tests with new behavior where you can.
- **UI:** strict TypeScript, no `any`, no component library. API types and fetch helpers live in `web/src/api.ts`. Every screen needs loading, empty and error states.
- **Python:** standard library only (no pip dependencies) in `runner/` and `integrations/`.
- **Hook:** `integrations/claude-code/post_tool_use.py` must never block Claude Code. It must always exit 0, use short timeouts, and send nothing beyond tool name, repo and branch unless `CONSOLE_LOG_IO=1`.
- **Docs:** every claim in `README.md` and `docs/` must be true today or marked "planned". If you change behavior, change the docs in the same PR.
- **Secrets:** never commit `.env*`, `*.tfstate` or keys. The credentials in `docker-compose.yml` are for local use only.

## Always ask a human before

Changing the `runs.Store` interface or `db/migrations/`, changing what the hook sends, adding auth/CORS or exposing the API publicly, adding Terraform resources, or making breaking dependency upgrades.
