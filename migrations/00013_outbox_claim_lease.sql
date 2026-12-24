-- +goose Up
ALTER TABLE outbox ADD COLUMN claim_until TIMESTAMPTZ;

CREATE INDEX outbox_ready_to_claim_idx
    ON outbox (claim_until, id)
    WHERE published_at IS NULL;

-- +goose Down
DROP INDEX outbox_ready_to_claim_idx;
ALTER TABLE outbox DROP COLUMN claim_until;
