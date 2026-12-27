-- +goose Up
ALTER TABLE payments
    ADD COLUMN processor_state TEXT NOT NULL DEFAULT 'not_charged'
    CHECK (processor_state IN ('not_charged', 'succeeded'));

-- Approved rows are written only after the configured processor accepts charge.
UPDATE payments SET processor_state = 'succeeded' WHERE status = 'approved';

-- +goose Down
ALTER TABLE payments DROP COLUMN processor_state;
