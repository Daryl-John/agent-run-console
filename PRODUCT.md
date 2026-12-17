# Product

Agent Run Console is an open-source console for watching AI agent runs on your own machine. Every model call and tool call a run makes becomes a step on a timeline, with its input, output, latency, tokens and errors.

## Users

Developers who run AI agents and need to see exactly what an agent did when it behaves oddly, and who want to try the same task on different models.

## Main jobs

- **Record:** runs arrive from the built-in Python runner and from Claude Code session hooks. Codex runs are planned.
- **Replay:** step through a finished or live run on the timeline. Re-running a task on another model is planned.
- **Compare runs:** side-by-side comparison is planned (the Compare screen is a placeholder).
- **Save and benchmark prompts:** saving, renaming, editing and deleting prompts is built. Running a prompt on several models is built (one run per model). Live lanes and batch history are planned.

## Tone and design principles

- **Accuracy:** show what happened, and say plainly what is built and what is planned.
- **Clarity:** a plain, dense, readable interface with loading, empty and error states on every screen.
- **No surprises about data:** data stays on your machine unless you choose a hosted model provider (`--provider anthropic`), which sends the task and tool results to that provider. Runs and prompts are kept in memory by default, or in your local Postgres if you set `DATABASE_URL`. Hooks send only tool name, repo and branch unless you set `CONSOLE_LOG_IO=1`.

## Built and planned

Built: Go API, Runs screen, Prompts screen (save, edit, delete), runner, Claude Code hooks. Planned: Compare and Evals screens, running prompts across models, Codex runs, OpenTelemetry, hosted deployment, auth.
