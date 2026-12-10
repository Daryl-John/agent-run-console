CREATE TABLE runs (
    id           UUID PRIMARY KEY,
    task         TEXT        NOT NULL,
    source       TEXT        NOT NULL DEFAULT 'console' CHECK (source IN ('console', 'claude_code', 'codex')),
    model        TEXT        NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'passed', 'failed', 'done')),
    repo         TEXT,
    branch       TEXT,
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at     TIMESTAMPTZ,
    eval_result  TEXT
);

CREATE TABLE steps (
    id          BIGSERIAL PRIMARY KEY,
    run_id      UUID        NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    seq         INT         NOT NULL,
    kind        TEXT        NOT NULL CHECK (kind IN ('model', 'tool')),
    name        TEXT        NOT NULL,
    input       JSONB,
    output      JSONB,
    latency_ms  INT         NOT NULL DEFAULT 0,
    tokens_in   INT         NOT NULL DEFAULT 0,
    tokens_out  INT         NOT NULL DEFAULT 0,
    error       TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (run_id, seq)
);

CREATE TABLE eval_suites (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    prompt_version  TEXT NOT NULL
);

CREATE TABLE eval_cases (
    id          BIGSERIAL PRIMARY KEY,
    suite_id    BIGINT NOT NULL REFERENCES eval_suites (id) ON DELETE CASCADE,
    task        TEXT   NOT NULL,
    check_kind  TEXT   NOT NULL,
    check_args  JSONB  NOT NULL DEFAULT '{}'
);

CREATE TABLE eval_results (
    id       BIGSERIAL PRIMARY KEY,
    case_id  BIGINT  NOT NULL REFERENCES eval_cases (id) ON DELETE CASCADE,
    run_id   UUID    NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    model    TEXT    NOT NULL,
    passed   BOOLEAN NOT NULL,
    detail   TEXT
);

CREATE INDEX steps_run_idx ON steps (run_id, seq);
CREATE INDEX runs_started_idx ON runs (started_at DESC);
