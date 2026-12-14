CREATE TABLE prompts (
    id          UUID PRIMARY KEY,
    name        TEXT        NOT NULL,
    task        TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE batches (
    id          UUID PRIMARY KEY,
    prompt_id   UUID        NOT NULL REFERENCES prompts (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE runs ADD COLUMN batch_id UUID REFERENCES batches (id) ON DELETE SET NULL;

CREATE INDEX batches_prompt_idx ON batches (prompt_id, created_at DESC);
CREATE INDEX runs_batch_idx ON runs (batch_id);
