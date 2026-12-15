# AGENTS.md

Guide for coding agents and contributors. Read `factory/PROJECT.md` for what is built, what is planned, and what must always be escalated to a human.

## Layout

```
api/            Go API (net/http, in-memory or Postgres store, SSE)   module: github.com/Daryl-John/agent-run-console/api
                api/internal/launch starts runner processes from POST /api/launch: it starts host processes, so it is a security hot spot
web/            React + TypeScript + Vite UI
runner/         Python demo runner and tools (standard library only)
integrations/   Claude Code PostToolUse hook (standard library only)
db/migrations/  Postgres schema (applied by the API at start when DATABASE_URL is set)
infra/          Terraform scaffold (no resources yet)
PRODUCT.md      Product brief: what the console is, who it is for, built vs planned
docs/           Architecture, data model, screens
factory/        Factory config; checks.sh is the gate
```

## Fresh checkout

Requirements: Go 1.22+, Node 20.19+ (or 22.12+), Python 3.11+. Docker is optional: it only provides the local Postgres, which the API uses when `DATABASE_URL` is set.

```bash
(cd api && go vet ./... && go test -race -count=1 ./...)
(cd web && npm ci && npm run build && npm test)
python3 -m py_compile runner/*.py integrations/claude-code/*.py
python3 -m unittest discover -s integrations/claude-code -p 'test_*.py'
python3 -m unittest discover -s runner -p 'test_*.py'
```

`factory/checks.sh` runs all of the above. Run it before pushing. CI also runs the Postgres suite (with `REQUIRE_POSTGRES_TESTS=1`, so a missing database fails instead of skipping) and the restart smoke test `runner/smoke.py` against a `postgres:16` service. The gate has no database, so it skips the Postgres tests and only compiles `smoke.py`. CI also runs the web tests (`npm test`), but `factory/checks.sh` does not yet, because a human must add them.

Use `npm ci`, not `npm install`: the lockfile is committed. A fresh git worktree has no `web/node_modules`, so install there first.

## Run it locally

```bash
# API on 127.0.0.1:8080 (override with ADDR=:18080; ADDR=:8080 listens on all interfaces). Runs and prompts live in memory and vanish on restart.
cd api && go run ./cmd/api

# Same, on Postgres: `docker compose up -d db`, then set DATABASE_URL. The API applies pending db/migrations at start (so run it from api/), and fails fast if it can't connect or migrate.
cd api && DATABASE_URL='postgres://console:console@localhost:5432/console?sslmode=disable' go run ./cmd/api

# Postgres tests: skipped unless TEST_DATABASE_URL points at a separate test database (see README).
cd api && TEST_DATABASE_URL='postgres://console:console@localhost:5432/console_test?sslmode=disable' go test -race -count=1 ./internal/runs/ ./internal/prompts/

# Smoke test: builds the API, runs the mock runner on Postgres, restarts the API, checks the run and a saved prompt persisted.
docker compose up -d db
DATABASE_URL='postgres://console:console@localhost:5432/console?sslmode=disable' python3 runner/smoke.py

# Launch token: POST /api/launch needs the X-Launch-Token header to match CONSOLE_LAUNCH_TOKEN.
# Export it in both shells (e.g. export CONSOLE_LAUNCH_TOKEN=$(openssl rand -hex 16)); the Vite proxy adds the header. Unset: only mock and ollama launches work.

# UI on :5173. Vite proxies /api to 127.0.0.1:8080.
cd web && npm run dev

# Demo run with the mock model, no keys needed. CONSOLE_API sets the API address.
python3 runner/runner.py --task "Triage support ticket" --provider mock
```

If you run the API on another port, set `CONSOLE_API=http://localhost:<port>` for the runner and hook. The UI's proxy target is fixed at 127.0.0.1:8080 in `web/vite.config.ts`.

When you start a server to test something, use the port the factory gave you, and stop it by its pid when you are done. Never use broad `pkill` patterns.

## Conventions

- **API:** handlers in `api/internal/httpapi`, store in `api/internal/runs`. Validate input in the handler or store and return 400 for bad input (validation errors wrap `runs.ErrInvalid`), 404 for a missing run, 409 for finishing an already finished run, 413 for a body over 1 MiB, 500 for anything else. Any new `Store` method needs a test. Keep the `Store` interface Postgres-ready: do not add methods that only make sense in memory. `MemStore` and `PGStore` are the two `Store` implementations. They share validation (`validate.go`) and in-process SSE fan-out (`fanout.go`). Add new `Store` behaviour to the shared suite `runStoreSuite` so both run it. `PGStore` uses parameterised SQL only and never returns raw database errors. Never put the password from `DATABASE_URL` in an error or a log line. Prompt storage lives in `api/internal/prompts` (`PromptStore`, separate from `runs.Store`); add new `PromptStore` behaviour to `promptStoreSuite`. In that package 404 means a missing prompt. `MemStore` and `PGStore` are the two `PromptStore` implementations, and `promptStoreSuite` runs against both. `prompts.PGStore` follows the same rules as `runs.PGStore`: parameterised SQL only, and no raw database errors.
- **Tests:** Go tests use `httptest`; run with `-race`. Python has standard-library `unittest` tests for the hook in `integrations/claude-code/test_post_tool_use.py` and the runner in `runner/test_runner.py` and `runner/test_anthropic_provider.py` and `runner/test_openrouter_provider.py` (stubbed HTTP, no network or key) (run with the discover command above, or `python3 integrations/claude-code/test_post_tool_use.py`); web tests use Vitest with jsdom and Testing Library, live next to the component as `*.test.tsx`, use explicit imports from `vitest` with no globals, and run with `cd web && npm test`. Add tests with new behavior where you can. Launch accepts `openrouter:<model>` only for models in `CONSOLE_OPENROUTER_MODELS` while `OPENROUTER_API_KEY` is set; the runner reads that key from its inherited environment, never from argv.
- **UI:** strict TypeScript, no `any`, no component library. API types and fetch helpers live in `web/src/api.ts`. Every screen needs loading, empty and error states.
- **Python:** standard library only (no pip dependencies) in `runner/` and `integrations/`.
- **Hook:** `integrations/claude-code/post_tool_use.py` must never block Claude Code. It must always exit 0, use short timeouts, and send nothing beyond tool name, repo and branch unless `CONSOLE_LOG_IO=1`, and the I/O sent then must pass through `redact.py`.
- **Docs:** every claim in `README.md` and `docs/` must be true today or marked "planned". If you change behavior, change the docs in the same PR.
- **Secrets:** never commit `.env*`, `*.tfstate` or keys. The credentials in `docker-compose.yml` are for local use only.

## Always ask a human before

Changing the `runs.Store` interface or `db/migrations/`, changing what the hook sends, adding auth/CORS or exposing the API publicly, adding Terraform resources, or making breaking dependency upgrades.
