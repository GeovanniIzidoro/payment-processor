-- +goose Up
CREATE TABLE consumer_inbox (
    consumer_name TEXT NOT NULL,
    event_id UUID NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('processing', 'completed', 'dead_lettered')),
    claim_until TIMESTAMPTZ,
    attempts INTEGER NOT NULL DEFAULT 1 CHECK (attempts > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer_name, event_id)
);

CREATE INDEX consumer_inbox_processing_idx
    ON consumer_inbox (claim_until)
    WHERE state = 'processing';

-- +goose Down
DROP TABLE consumer_inbox;
