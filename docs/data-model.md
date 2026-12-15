# Data model

`db/migrations/*.sql` holds the Postgres schema. When `DATABASE_URL` is set, the API applies the files it has not yet applied, in filename order, at start (from `../db/migrations`, so it must start from `api/`). Each applied version is recorded in `schema_migrations`. A database that already has `runs` but no recorded versions is baselined: `001_init` is recorded without being run. The API reads and writes `runs` and `steps` in Postgres when `DATABASE_URL` is set, and otherwise keeps them in memory with the same fields. `002_prompts` adds `prompts`, `batches` and a nullable `runs.batch_id`. The API reads and writes `prompts` and `batches` in Postgres when `DATABASE_URL` is set, and otherwise keeps them in memory (lost on restart). Deleting a prompt deletes its batches, and runs that pointed at them keep existing with a NULL `batch_id`. `003_batch_run_ids` adds `batches.run_ids`. A batch records its runs there (set by `POST /api/launch`), so on Postgres they survive a restart. `runs.batch_id` is still not set by the API (planned; setting it would change the `runs.Store` contract, which needs a human decision). The `eval_*` tables are planned and not used yet.

| Table | Status | Key fields |
| --- | --- | --- |
| `schema_migrations` | used by the API (Postgres only) | version (filename without `.sql`), applied_at |
| `runs` | used by the API (Postgres or memory) | id, task, source (`console`, `claude_code`, `codex` (set by `POST /api/launch` for Codex runs)), model, status, repo, branch, started_at, ended_at, eval_result, batch_id (planned: not set by the API yet) |
| `steps` | used by the API (Postgres or memory) | id, run_id, seq, kind (`model`, `tool`), name, input (JSON), output (JSON), latency_ms, tokens_in, tokens_out, error |
| `prompts` | used by the API (Postgres or memory) | id, name, task, created_at, updated_at |
| `batches` | used by the API (Postgres or memory) | id, prompt_id, run_ids (the runs a launch started, in launch order), created_at |
| `eval_suites` | unused (planned Evals) | id, name, prompt_version |
| `eval_cases` | unused (planned Evals) | id, suite_id, task, check_kind, check_args (JSON) |
| `eval_results` | unused (planned Evals) | id, case_id, run_id, model, passed, detail |

Steps are append-only. A run's totals (duration, tokens, errors) are computed from its steps in the UI.
