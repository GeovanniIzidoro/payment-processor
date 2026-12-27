-- +goose Up
ALTER TABLE outbox ADD COLUMN event_id UUID NOT NULL DEFAULT gen_random_uuid();
CREATE UNIQUE INDEX outbox_event_id_idx ON outbox (event_id);

-- +goose Down
DROP INDEX outbox_event_id_idx;
ALTER TABLE outbox DROP COLUMN event_id;
