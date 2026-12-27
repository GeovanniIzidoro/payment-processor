-- +goose Up
ALTER TABLE payments
    ADD COLUMN processor_reference TEXT,
    ADD COLUMN processor_status TEXT,
    ADD COLUMN processor_remote_status TEXT,
    ADD COLUMN processor_reconciled_at TIMESTAMPTZ;

CREATE INDEX payments_processor_reconcile_idx
    ON payments (processor_reconciled_at, created_at)
    WHERE processor_reference IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS payments_processor_reconcile_idx;
ALTER TABLE payments
    DROP COLUMN processor_reconciled_at,
    DROP COLUMN processor_remote_status,
    DROP COLUMN processor_status,
    DROP COLUMN processor_reference;
