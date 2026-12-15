# Screens

The UI has four tabs in the top bar, next to the title: Runs, Prompts, Compare and Evals. Runs and Prompts are built. Compare and Evals are labelled "planned" and show a placeholder.

## Run detail (Runs tab, built)

- **Sidebar:** a Source filter (All, Console, Claude Code, Codex), then the run list. Each run shows its task, then source, model and status. With no runs, it says "No runs yet. Start one with the runner." The Codex filter shows Codex runs started by `POST /api/launch` (needs `CONSOLE_ENABLE_CODEX=1`).
- **Refresh:** the run list refreshes about every 5 seconds, keeping the selection while that run is still listed. A notice shows when the live step stream disconnects or a list refresh fails, and the stream is reopened once refreshes succeed again.
- **Header:** the task, then source, model, status, and repo@branch when the run has them.
- **Summary cards:** Eval, Duration, Tokens, Steps and Errors. Eval shows the run's `pass` or `fail` (in red), or `—` while it is running or when the source reports no eval result (Claude Code runs). The other cards are computed from the run's steps. Steps counts every step, prompts included, and shows "N prompts" below the count when there are any. The header status and the Eval card follow the refreshed run list, so a run watched to its end updates without reselecting it.
- **Timeline:** one row per step: an icon for model or tool call, the name, a bar showing when it ran within the run, and its latency. Steps with an error are marked with the `err` style. A step with kind `model` and name `user_prompt` (what the Claude Code hook sends; the API does not guarantee it) is the user's prompt, not a model call. It shows as a "Prompt" row with a `»` glyph and `—` instead of a latency. A `tool` step with that name is shown as a normal tool step.
- **Step panel:** click a step to see "Step N: name" (for a prompt, "Step N: Prompt (user_prompt)"), its error if any, and its input and output. String values show as plain text with real line breaks. A value the hook truncated shows its decoded text with the `[truncated: …]` marker on its own line. Other values show as pretty-printed JSON. Long unbroken tokens wrap.

### Planned for Run detail

Not built: model picker, New run button, search box, run age, MCP tool count, cost card, retry highlighting, Replay and "Compare with…" buttons, and an MCP server and status line in the step panel.

## Prompts (built: save, edit, delete)

- **List:** the left column shows saved prompts by name, newest first, with a New prompt button. It shows "Loading prompts…" while loading, a message when there are none, and the error with a Retry button when loading fails. The list loads once and does not refresh by itself.
- **Editor:** a Name field (up to 200 characters) and a Task field. Save creates a new prompt or replaces the selected one (rename and edit are the same save). A validation error from the API shows next to the form and your input is kept. Other failures show a message in the editor and your input is kept.
- **Delete:** asks "Delete <name>?" inline with Delete and Cancel buttons.
- Prompts are stored through `/api/prompts`: in Postgres when `DATABASE_URL` is set, otherwise in memory and lost when the API restarts.

### Planned for Prompts

Not built: the model picker and Run button, live side-by-side lanes for each model, and per-prompt batch history.

## Compare (planned)

The UI shows a placeholder. Planned design:

- Two pickers, Run A and Run B (usually the same task with different models or sources).
- A metric table: eval result, duration, tokens, tool calls and errors, cost, and the difference.
- Each run's steps side by side, with steps that appear in only one run highlighted.
- Preset: "same task, Claude Code vs Codex".

## Evals (planned)

The UI shows a placeholder. Planned design:

- Suite name, case count and a prompt version picker; a Run eval suite button.
- One summary card per model: cases passed and average time per case.
- A table of cases: the case, what its check tests, and pass/fail for each model. Each result links to its run.
- Checks are plain code (a tool was called, a field matches, a word count), not model grading.
