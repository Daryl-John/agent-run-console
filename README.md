# Agent Run Console

An open-source console for watching AI agent runs on your own machine. Replaying and comparing runs are planned.

![Run detail screen](docs/run-detail.png)

## Why this exists

When an agent does something odd, you want to see exactly what it did, step by step.

- Every model call and tool call a run makes becomes a step on a live timeline, with its input, output, latency, tokens and errors.
- Everything runs locally. Runs are kept in memory, so they are lost when the API restarts.
- Rerunning a task with another model, side-by-side comparison and a small eval suite are planned.

## Status

| Feature | Status | Notes |
| --- | --- | --- |
| Go API with in-memory store | built | Runs are lost on restart. No auth. |
| Live step stream (SSE) | built | `GET /api/runs/{id}/stream` |
| Run detail screen | built | Run list, summary cards, timeline, step input and output |
| Python runner (`mock` and `ollama` providers) | built | Scripted demo tools with fake data; the runner reports every run as passed |
| Claude Code `PostToolUse` hook | built | Sends tool name, repo and branch; inputs and outputs only with `CONSOLE_LOG_IO=1` |
| Compare screen | planned | Placeholder in the UI |
| Evals screen | planned | Placeholder in the UI |
| Replay / rerun with another model | planned | |
| Hosted model providers (Anthropic, OpenAI) | planned | |
| MCP proxy and MCP server | planned | |
| OpenTelemetry ingest | planned | |
| Codex integration | planned | The Source filter lists Codex, but nothing sends Codex runs yet |
| Postgres store | planned | Schema exists in `db/migrations/`, unused by the API |
| AWS infrastructure | planned | Terraform scaffold, no resources |
| Public demo and deploy | planned | CI only runs vet, test, build and py_compile |

## Runs come from

- **The built-in runner:** a small scripted agent loop that uses the `mock` model or a local model through Ollama, with demo tools that return fake data. Hosted models and MCP are planned.
- **Claude Code:** through the `PostToolUse` hook. OpenTelemetry export is planned.
- **Codex:** planned.

## Screens

| Screen | Status | What it shows |
| --- | --- | --- |
| Run detail | built | Source filter and run list, summary cards (duration, tokens, steps, errors), a timeline of model and tool calls, and the selected step's input and output |
| Compare | planned | Placeholder in the UI. Planned: two runs of the same task side by side |
| Evals | planned | Placeholder in the UI. Planned: pass/fail for each eval case against each model |

Details: [docs/screens.md](docs/screens.md).

## Architecture

Planned parts are labelled "planned" in the diagram.

```mermaid
flowchart TB
  UI["React UI"] --> API["Go API<br/>in-memory store, SSE"]
  Runner["Agent runner<br/>mock or Ollama"] --> API
  CC["Claude Code<br/>PostToolUse hook"] --> API
  API -. planned .-> DB[("Postgres<br/>planned")]
  Runner -. planned .-> Models["Hosted models and MCP proxy<br/>planned"]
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
db/migrations/  Postgres schema (not used by the API yet)
integrations/   Claude Code hook (Codex is planned)
infra/          Terraform scaffold, no resources yet
docs/           Architecture, data model, screens
```

## Run it locally

Requirements: Go 1.22+, Node 20+, Python 3.11+. Docker is optional and not used by the API yet.

Run each command in its own terminal, from the repo root.

```bash
# 1. API (in-memory store)
(cd api && go run ./cmd/api)          # http://localhost:8080

# 2. UI
(cd web && npm ci && npm run dev)     # http://localhost:5173

# 3. A demo run with the mock model (no API keys needed)
python3 runner/runner.py --task "Triage support ticket" --provider mock
```

`ADDR` sets the API listen address (default `:8080`). `CONSOLE_API` sets the API address for the runner and hook. The UI's proxy target is fixed at `localhost:8080`.

To use a local model instead, install [Ollama](https://ollama.com), pull a small model, and run with `--provider ollama --model <name>`.

## Roadmap

1. **Record runs** (built): API stores runs and steps; runner posts events; UI lists runs.
2. **Live timeline** (built): SSE stream to the UI; step inspector.
3. **MCP proxy and replay** (planned): log every MCP tool call; rerun a task with another model.
4. **Cloud** (planned): Postgres, Terraform for AWS (ECS Fargate, RDS, S3 + CloudFront), GitHub Actions deploy, public demo.
5. **Claude Code and Codex** (partly built): the Claude Code hook and the Source filter exist. Planned: OpenTelemetry ingest, Codex, "Claude Code vs Codex" compare preset.
6. **Evals** (planned): suites, code-based checks, pass/fail matrix.
7. **Optional** (planned): Helm chart and a Kubernetes deploy path.

## Privacy

The Claude Code hook sends only the tool name, repo and branch. Tool inputs and outputs are sent only when `CONSOLE_LOG_IO=1`. Runs are kept in memory on your machine. A public deployment is planned; don't point one at work sessions.

## License

MIT
