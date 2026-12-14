# Data model

See `db/migrations/001_init.sql` for the schema. The API reads and writes `runs` and `steps` today (in Postgres when `DATABASE_URL` is set). The `eval_*` tables are planned and not used yet.

| Table | Key fields |
| --- | --- |
| `runs` | id, task, source (`console`, `claude_code`, `codex`), model, status, repo, branch, started_at, ended_at, eval_result |
| `steps` | id, run_id, seq, kind (`model`, `tool`), name, input (JSON), output (JSON), latency_ms, tokens_in, tokens_out, error |
| `eval_suites` | id, name, prompt_version |
| `eval_cases` | id, suite_id, task, check_kind, check_args (JSON) |
| `eval_results` | id, case_id, run_id, model, passed, detail |

Steps are append-only. A run's totals (duration, tokens, errors) are computed from its steps.
