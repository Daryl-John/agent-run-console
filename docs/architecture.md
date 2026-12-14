# Architecture

## Components

| Component | Tech | Job |
| --- | --- | --- |
| UI | React, TypeScript, Vite | Run list, timeline, compare, evals |
| API | Go (`net/http`) | Store runs and steps, ingest events, stream them to the UI over SSE |
| Database | Postgres | Runs and steps today; eval cases and results (planned) |
| Runner | Python | Runs an agent loop against a model provider and MCP tools, posting each step as an event |
| MCP proxy | Python | Sits in front of any MCP server and records every tool call |
| Infra | Terraform, AWS | ECS Fargate (API, runner), RDS Postgres, S3 + CloudFront (UI) |

## Storage

The API persists runs and steps to Postgres when `DATABASE_URL` is set, and otherwise keeps them in memory. SSE fan-out is in-process, so running multiple API instances is not supported (cross-process fan-out is planned).

## How a run flows

1. The UI starts a run (`POST /api/runs`), or an external source (Claude Code, Codex) begins sending events.
2. The runner works through the task. After each model call or tool call it posts a step (`POST /api/runs/{id}/events`).
3. The API saves the step and pushes it to every browser watching that run (`GET /api/runs/{id}/stream`, Server-Sent Events).
4. When the run ends, its eval checks run and the result is saved.

## Model providers

The runner talks to one interface with several implementations:

- `mock`: scripted replies, for tests and demos with no keys
- `ollama`: a local model on the laptop
- `anthropic`, `openai`: hosted models (planned)

The public demo uses hosted models, so it works when the laptop is off.

## Claude Code and Codex

- **OpenTelemetry:** both tools can export events and traces. The API (or an OpenTelemetry Collector in front of it) receives them and maps sessions to runs and tool spans to steps.
- **Hooks:** a Claude Code `PostToolUse` hook (see `integrations/claude-code`) posts each tool call with repo and branch tags. Codex supports lifecycle hooks too.
- **MCP:** the console can also be registered as an MCP server, so an agent can ask it for recent or failed runs.

## Cost control

One small Fargate task, a small Postgres instance, and `terraform destroy` when not demoing.
