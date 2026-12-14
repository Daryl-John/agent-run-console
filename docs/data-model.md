# Data model

`db/migrations/001_init.sql` holds the Postgres schema. The API does not use it yet: it keeps runs and steps in memory with the same fields (Postgres is planned).

| Table | Status | Key fields |
| --- | --- | --- |
| `runs` | in memory today | id, task, source (`console`, `claude_code`, `codex` (planned)), model, status, repo, branch, started_at, ended_at, eval_result |
| `steps` | in memory today | id, run_id, seq, kind (`model`, `tool`), name, input (JSON), output (JSON), latency_ms, tokens_in, tokens_out, error |
| `eval_suites` | unused (planned Evals) | id, name, prompt_version |
| `eval_cases` | unused (planned Evals) | id, suite_id, task, check_kind, check_args (JSON) |
| `eval_results` | unused (planned Evals) | id, case_id, run_id, model, passed, detail |

Steps are append-only. A run's totals (duration, tokens, errors) are computed from its steps in the UI.
