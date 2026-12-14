# Screens

The UI has three screens, joined by tabs in the top bar: Runs, Compare and Evals. The top bar also holds the model picker and a New run button.

## Run detail (Runs tab)

- **Run list (left):** search box, then recent runs. Each shows the task, model, status (passed, failed, running) and age. A Source filter (console, Claude Code, Codex) sits above the list.
- **Refresh:** the run list refreshes about every 5 seconds, keeping the selection while that run is still listed. A notice shows when the live step stream disconnects.
- **Header:** task name; model, number of MCP tools, eval result and start time; Replay and "Compare with…" buttons.
- **Summary cards:** duration, tokens, cost, and steps / errors.
- **Timeline:** one row per step: type (model call, tool call, error), name, a bar showing when it ran within the run, and its latency. Errors and retries are highlighted.
- **Step inspector:** for the selected step, the MCP server, a status line, and the input and output as JSON.

## Compare (planned)

- Two pickers, Run A and Run B (usually the same task with different models or sources).
- A metric table: eval result, duration, tokens, tool calls and errors, cost, and the difference.
- Each run's steps side by side, with steps that appear in only one run highlighted.
- Preset: "same task, Claude Code vs Codex".

## Evals (planned)

- Suite name, case count and a prompt version picker; a Run eval suite button.
- One summary card per model: cases passed and average time per case.
- A table of cases: the case, what its check tests, and pass/fail for each model. Each result links to its run.
- Checks are plain code (a tool was called, a field matches, a word count), not model grading.
