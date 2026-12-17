# Agent Run Console

An open-source console for watching AI agent runs on your own machine. Replaying and comparing runs are planned.

![Run detail screen](docs/run-detail.png)

## Why this exists

When an agent does something odd, you want to see exactly what it did, step by step.

- Every model call and tool call a run makes becomes a step on a live timeline, with its input, output, latency, tokens and errors.
- Everything runs locally. Runs and prompts are kept in memory by default, so they are lost when the API restarts. Set `DATABASE_URL` to keep them in Postgres.
- Rerunning a task with another model, side-by-side comparison and a small eval suite are planned.

## Status

| Feature | Status | Notes |
| --- | --- | --- |
| Go API with in-memory store | built | The default. Runs are lost on restart. No auth. |
| Postgres store | built | Used when `DATABASE_URL` is set. SSE fan-out is single-process |
| Live step stream (SSE) | built | `GET /api/runs/{id}/stream` |
| Run detail screen | built | Run list, summary cards, timeline, step input and output |
| Python runner (`mock`, `ollama`, `anthropic` and `openrouter` providers) | built | Demo tools with fake data. `mock` and `ollama` run a script and finish each run as passed or failed: step errors, the turn cap and optional `--expect-contains` / `--expect-file` checks decide. `anthropic` and `openrouter` run a model-driven tool loop |
| Claude Code hooks (`SessionStart`, `UserPromptSubmit`, `PostToolUse`, `SessionEnd`) | built | Session start opens the run and session end finishes it as `done`; each tool call sends tool name, repo and branch; inputs and outputs, and user prompts (as `user_prompt` steps), only with `CONSOLE_LOG_IO=1`, redacted (best-effort) and truncated, see the [hook README](integrations/claude-code/README.md#inputs-and-outputs-console_log_io1) |
| Saved prompts API (`/api/prompts`) | built | Persisted in Postgres when `DATABASE_URL` is set, otherwise in memory and lost on restart |
| Batch launch API (`POST /api/launch`) | built | One prompt on several models, one run per model, loopback callers only with a localhost `Host` header (blocks DNS rebinding), and an `X-Launch-Token` header that must match `CONSOLE_LAUNCH_TOKEN` (the Vite dev proxy adds it; without the variable only mock and ollama launch). Models are `mock`, `mock:<label>` and `ollama:<name>` for names in `CONSOLE_OLLAMA_MODELS` (comma-separated), and `openrouter:<model>` for ids in `CONSOLE_OPENROUTER_MODELS` (empty by default; needs `OPENROUTER_API_KEY`), `claude-code` (off unless `CONSOLE_CLAUDE_CODE=1`; needs the token; runs the local `claude` CLI) and `codex` (off unless `CONSOLE_ENABLE_CODEX=1`; needs the token; runs the local `codex` CLI). An optional `sandbox` field (`read-only` by default, or `workspace-write`; anything else is a 400) applies to `claude-code` and `codex` only. The Prompts screen has a Run panel for saved prompts: models are chosen from a picker fed by `GET /api/models` (default `mock`, up to 4; free-text entry if the list fails to load), and a Sandbox selector (`read-only` default, or `workspace-write`) appears when `claude-code` or `codex` is chosen. `GET /api/models` lists `mock`, the configured ollama and openrouter models, `claude-code` and `codex` with a name, provider and `enabled` flag only (no keys, tokens or paths; no token needed). Run detail shows a Cost card for `claude-code` runs, which record `total_cost_usd` |
| Compare screen | planned | Placeholder in the UI |
| Evals screen | planned | Placeholder in the UI |
| Replay / rerun with another model | planned | |
| Hosted model provider: Anthropic | built | `--provider anthropic`; needs your own API key |
| Hosted model provider: OpenRouter | built | `--provider openrouter --model <id>`; needs your own API key |
| MCP proxy and MCP server | planned | |
| OpenTelemetry ingest | planned | |
| Codex integration | partly built | Launch is built (`codex` model in `POST /api/launch`, off unless `CONSOLE_ENABLE_CODEX=1`). Codex hooks and OpenTelemetry are planned |
| AWS infrastructure | planned | Terraform scaffold, no resources |
| Public demo and deploy | planned | CI runs vet, the race-enabled Go tests (including the Postgres tests, against a `postgres:16` service), a restart smoke test (`runner/smoke.py`), `npm ci`, the web build and the web tests (`npm test`), py_compile and the hook and runner unit tests. It does not deploy |

## Runs come from

- **The built-in runner:** a small agent runner with demo tools that return fake data. It uses a scripted loop with the `mock` model or a local model through Ollama, or a model-driven tool loop with Anthropic or OpenRouter. MCP is planned.
- **Claude Code:** through the `SessionStart`, `UserPromptSubmit`, `PostToolUse` and `SessionEnd` hooks. OpenTelemetry export is planned.
- **Codex:** launch built (opt-in); hooks and OpenTelemetry planned.

## Screens

| Screen | Status | What it shows |
| --- | --- | --- |
| Run detail | built | Source filter and run list, summary cards (duration, tokens, steps, errors), a timeline of model and tool calls, and the selected step's input and output |
| Prompts | built (save, edit, delete) | Save, rename, edit and delete prompts. Run a saved prompt on several models from the Run panel. Planned: live side-by-side lanes, batch history |
| Compare | planned | Placeholder in the UI. Planned: two runs of the same task side by side |
| Evals | planned | Placeholder in the UI. Planned: pass/fail for each eval case against each model |

Details: [docs/screens.md](docs/screens.md).

## Architecture

Planned parts are labelled "planned" in the diagram.

```mermaid
flowchart TB
  UI["React UI"] --> API["Go API<br/>in-memory or Postgres store, SSE"]
  Runner["Agent runner<br/>mock, Ollama, Anthropic or OpenRouter"] --> API
  CC["Claude Code<br/>session hooks"] --> API
  API -. "when DATABASE_URL is set" .-> DB[("Postgres")]
  Runner -. planned .-> Models["MCP proxy<br/>planned"]
  CX["Codex<br/>planned"] -.-> API
  OT["OpenTelemetry ingest<br/>planned"] -.-> API
  AWS["AWS: Terraform, ECS Fargate,<br/>S3 + CloudFront<br/>planned"] -.-> API
```

More: [docs/architecture.md](docs/architecture.md) and [docs/data-model.md](docs/data-model.md).

## Repository layout

```
api/            Go API: runs, steps, event ingest, live stream (SSE)
web/            React + TypeScript UI (Vite)
runner/         Python demo runner and tools
db/migrations/  Postgres schema (applied by the API at start when DATABASE_URL is set)
integrations/   Claude Code hook (Codex is planned)
infra/          Terraform scaffold, no resources yet
docs/           Architecture, data model, screens
```

## Run it locally

Requirements: Go 1.22+, Node 20.19+ (or 22.12+), Python 3.11+. Docker is optional: it only provides the local Postgres.

Run each command in its own terminal, from the repo root.

```bash
# 1. API (in-memory store by default; see Postgres below)
(cd api && go run ./cmd/api)          # http://127.0.0.1:8080

# 2. UI
(cd web && npm ci && npm run dev)     # http://localhost:5173

# 3. A demo run with the mock model (no API keys needed)
python3 runner/runner.py --task "Triage support ticket" --provider mock

# ...with a check: the run fails unless the final answer contains the text
python3 runner/runner.py --provider mock --expect-contains "(mock)"
```

The runner also takes `--expect-file PATH` (the file must exist when the run ends) and `--max-turns N` (cap on model calls, default 10). A run passes only if no step errored and every check holds; the reason is recorded as a last `eval_check` step. `get_customer` times out at random on purpose, so some demo runs fail.

`ADDR` sets the API listen address (default `127.0.0.1:8080`, loopback only; `ADDR=:8080` listens on all interfaces, which exposes the unauthenticated API to the network). `CONSOLE_API` sets the API address for the runner and hook. The UI's proxy target is fixed at `127.0.0.1:8080`.

`CONSOLE_LAUNCH_TOKEN` is the secret for `POST /api/launch`. Set it once and use it for both servers: `export CONSOLE_LAUNCH_TOKEN=$(openssl rand -hex 16)`, then `cd api && go run ./cmd/api` and `cd web && npm run dev` in shells that have it exported. The dev proxy adds it as the `X-Launch-Token` header on `/api/launch`; direct callers (curl) must send that header themselves. Without it the API generates a random token it never prints, so only mock and ollama launches work (without a header).

`CONSOLE_CLAUDE_CODE=1` turns on the `claude-code` launch model. It is off by default. It runs the `claude` CLI already logged in on this machine (it uses that login, not an API key), and each run costs money (about $0.11 for a trivial task). It needs `CONSOLE_LAUNCH_TOKEN` and is for local use only. Each run gets a fresh scratch directory with all hooks disabled, and the `sandbox` field picks read-only tools (`Read`, `Glob`, `Grep`) or those plus `Edit` and `Write`. Confinement relies on Claude Code's own permission system and `--restricted`, not on an OS sandbox. Runs time out after 10 minutes.

`CONSOLE_ENABLE_CODEX=1` lets `POST /api/launch` accept the `codex` model. It runs the logged-in local `codex` CLI (`codex exec --json`) on your machine, in a fresh temp directory that is deleted afterwards, with a 10 minute limit. It still needs the launch token. The codex child's environment drops `CONSOLE_LAUNCH_TOKEN`, `OPENAI_API_KEY`, `CODEX_ACCESS_TOKEN`, `CODEX_API_KEY` and `OPENROUTER_API_KEY`, so `codex` uses the machine's ChatGPT login and never bills an API key. Command output Codex produces is stored on the run's steps (truncated to 8192 characters each), so treat it like any other recorded tool output. Any other value leaves it off.

What each launch drops from its child's environment: every child drops `CONSOLE_LAUNCH_TOKEN`; `mock` and `ollama` runner children also drop `OPENROUTER_API_KEY` (`openrouter` runs keep it, since the runner reads it); `claude-code` drops `ANTHROPIC_API_KEY` and `OPENROUTER_API_KEY`; `codex` drops `OPENAI_API_KEY`, `CODEX_ACCESS_TOKEN`, `CODEX_API_KEY` and `OPENROUTER_API_KEY`.

### Postgres

The API keeps runs, steps, prompts and batches in memory unless `DATABASE_URL` is set. To persist them in Postgres:

```bash
docker compose up -d db
cd api && DATABASE_URL='postgres://console:console@localhost:5432/console?sslmode=disable' go run ./cmd/api
```

The log says `store: postgres` (or `store: memory`). If the database can't be reached, the API exits at startup. The compose credentials are for local use only.

The API applies pending migrations from `db/migrations` at start and records them in `schema_migrations`, so start it from `api/`. A database created earlier by the compose initdb mount is baselined: `001_init` is recorded without being run again. If the migrations can't be applied, the API exits with `migrations failed:` and the version and SQLSTATE. Retention of old runs and step inputs and outputs is planned.

SSE fan-out is in-process, so run a single API instance.

To run the Postgres tests, create a separate database and point `TEST_DATABASE_URL` at it. Each test creates and drops its own `test_*` schema. Without the variable they skip.

```bash
docker compose exec db psql -U console -c 'CREATE DATABASE console_test'
cd api && TEST_DATABASE_URL='postgres://console:console@localhost:5432/console_test?sslmode=disable' go test -race -count=1 ./internal/runs/ ./internal/prompts/
```

Set `REQUIRE_POSTGRES_TESTS=1` to make a missing `TEST_DATABASE_URL` fail the Postgres tests instead of skipping them. CI sets it.

To check that runs and a saved prompt survive an API restart, run the smoke test. It builds the API, runs the mock runner, saves a prompt, restarts the API and compares the run and the prompt before and after:

```bash
DATABASE_URL='postgres://console:console@localhost:5432/console?sslmode=disable' python3 runner/smoke.py
```

To use a local model instead, install [Ollama](https://ollama.com), pull a small model, and run with `--provider ollama --model <name>`.

To let Claude pick the tools, use the Anthropic provider (calls cost money):

```bash
export ANTHROPIC_API_KEY=...   # required; sent only to api.anthropic.com
python3 runner/runner.py --provider anthropic --max-turns 10 --max-run-tokens 50000
```

The model is `--model`, else `ANTHROPIC_MODEL`, else the default `claude-sonnet-5-5`. `--max-turns` (default 10) caps model calls and `--max-run-tokens` (default 50000) caps input plus output tokens; a run that hits a cap, or an API error, finishes as `failed`. The token cap is checked between calls, so one call can overshoot it. The tools still return demo data. The key is never posted to the console API.

To use OpenRouter instead (calls cost money):

```bash
export OPENROUTER_API_KEY=...   # required; sent only to openrouter.ai
python3 runner/runner.py --provider openrouter --model <id> --max-turns 10 --max-run-tokens 50000
```

`--model` is required. The loop and caps are the same as for Anthropic. To launch it through `POST /api/launch`, start the API with the key set and `CONSOLE_OPENROUTER_MODELS` (comma-separated model ids, empty by default) listing the ids you allow, then send `openrouter:<id>`. Any other `openrouter:` model, or any while the key is unset, is a 400.

## Roadmap

1. **Record runs** (built): API stores runs and steps; runner posts events; UI lists runs.
2. **Live timeline** (built): SSE stream to the UI; step inspector.
3. **MCP proxy and replay** (planned): log every MCP tool call; rerun a task with another model.
4. **Cloud** (partly built: the Postgres store exists). Planned: Terraform for AWS (ECS Fargate, RDS, S3 + CloudFront), GitHub Actions deploy, public demo.
5. **Claude Code and Codex** (partly built): the Claude Code hook and the Source filter exist. Codex launch is built (opt-in, `CONSOLE_ENABLE_CODEX=1`). Planned: OpenTelemetry ingest, Codex hooks, "Claude Code vs Codex" compare preset.
6. **Evals** (planned): suites, code-based checks, pass/fail matrix.
7. **Optional** (planned): Helm chart and a Kubernetes deploy path.

## Privacy

The Claude Code hooks send only the tool name, repo and branch, plus run creation at session start and a `done` finish at session end. Tool inputs and outputs are sent only when `CONSOLE_LOG_IO=1`, and then they are redacted (best-effort, so a secret can slip through) and truncated to 8192 characters; see the [hook README](integrations/claude-code/README.md#inputs-and-outputs-console_log_io1). With `CONSOLE_LOG_IO=1`, your prompts are also sent (redacted best-effort and truncated to 8192 characters), and redaction is weaker for free-text prompts; see [Prompts](integrations/claude-code/README.md#prompts-userpromptsubmit-console_log_io1). Runs and prompts are kept in memory on your machine, or in your local Postgres if you set `DATABASE_URL`. A `claude-code` launch sends the task to Anthropic through the `claude` CLI. A public deployment is planned; don't point one at work sessions.

## License

MIT
