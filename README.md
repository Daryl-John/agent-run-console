# Agent Run Console

An open-source console for watching, replaying and comparing AI agent runs.

Every model call and tool call an agent makes becomes a step on a live timeline, with its input, output, latency, tokens and errors. You can rerun the same task with a different model and compare the two runs side by side. A small eval suite shows which models and prompt versions pass.

It works with three sources of runs:

- **The built-in runner:** a small agent loop that calls hosted models (Claude, OpenAI) or a local model through Ollama, and calls tools through MCP.
- **Claude Code:** through OpenTelemetry export and `PostToolUse` hooks.
- **Codex:** through its OpenTelemetry export and lifecycle hooks.

> Status: early scaffold. See the [roadmap](#roadmap).

## Screens

| Screen | What it shows |
| --- | --- |
| Run detail | Run list, summary metrics, a timeline of model and tool calls, and the selected step's input and output |
| Compare | Two runs of the same task side by side: metrics, differences, and each run's steps |
| Evals | Pass/fail for each eval case against each model, with links to the runs |

Details: [docs/screens.md](docs/screens.md).

## Architecture

```mermaid
flowchart TB
  subgraph AWS["AWS (Terraform)"]
    UI["React UI<br/>S3 + CloudFront"] --> API["Go API<br/>ECS Fargate, SSE"]
    API --> DB[("Postgres<br/>runs, steps, evals")]
  end
  API --> Runner["Agent runner<br/>laptop or Fargate task"]
  Runner --> Models["Model providers<br/>Claude, OpenAI, Ollama"]
  Runner --> Proxy["MCP proxy<br/>logs every tool call"]
  CC["Claude Code<br/>OTel + hooks"] --> API
  CX["Codex<br/>OTel + hooks"] --> API
```

More: [docs/architecture.md](docs/architecture.md) and [docs/data-model.md](docs/data-model.md).

## Repository layout

```
api/            Go API: runs, steps, event ingest, live stream (SSE)
web/            React + TypeScript UI (Vite)
runner/         Python agent runner and demo tools
db/migrations/  Postgres schema
integrations/   Claude Code and Codex setup
infra/          Terraform for AWS
docs/           Architecture, data model, screens
```

## Run it locally

Requirements: Go 1.22+, Node 20+, Python 3.11+, and Docker for Postgres.

```bash
# 1. API (in-memory store by default; runs vanish on restart)
cd api && go run ./cmd/api          # http://localhost:8080

# 2. UI
cd web && npm install && npm run dev  # http://localhost:5173

# 3. A demo run with the mock model (no API keys needed)
python3 runner/runner.py --task "Triage support ticket" --provider mock
```

### Postgres

The API keeps runs in memory unless `DATABASE_URL` is set. To persist them in Postgres:

```bash
docker compose up -d db
cd api && DATABASE_URL='postgres://console:console@localhost:5432/console?sslmode=disable' go run ./cmd/api
```

The log says `store: postgres` (or `store: memory`). If the database can't be reached, the API exits at startup. The compose credentials are for local use only.

The migrations in `db/migrations` are applied only when the compose volume is first created. To apply them to an existing database, run `docker compose down -v` (this deletes its data) or `psql -f db/migrations/<file>` against it.

Live streaming (SSE) fan-out is in-process, so run a single API instance.

To run the Postgres tests, create a separate database and point `TEST_DATABASE_URL` at it. Each test creates and drops its own `test_*` schema. Without the variable they skip.

```bash
docker compose exec db psql -U console -c 'CREATE DATABASE console_test'
cd api && TEST_DATABASE_URL='postgres://console:console@localhost:5432/console_test?sslmode=disable' go test -race -count=1 ./internal/runs/
```

To use a local model instead, install [Ollama](https://ollama.com), pull a small model, and run with `--provider ollama --model <name>`.

## Roadmap

1. **Record runs:** API stores runs and steps; runner posts events; UI lists runs.
2. **Live timeline:** SSE stream to the UI; step inspector.
3. **MCP proxy and replay:** log every MCP tool call; rerun a task with another model.
4. **Cloud:** Postgres, Terraform for AWS (ECS Fargate, RDS, S3 + CloudFront), GitHub Actions deploy, public demo.
5. **Claude Code and Codex:** OpenTelemetry ingest, hooks, Source filter, "Claude Code vs Codex" compare preset.
6. **Evals:** suites, code-based checks, pass/fail matrix.
7. **Optional:** Helm chart and a Kubernetes deploy path.

## Privacy

Prompt and output logging is off by default for Claude Code and Codex sessions. Don't point a public deployment at work sessions; run a local instance for those.

## License

MIT
