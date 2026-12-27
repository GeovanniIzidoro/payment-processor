-- +goose Up
ALTER TABLE consumer_inbox ADD COLUMN claim_token UUID;

-- +goose Down
ALTER TABLE consumer_inbox DROP COLUMN claim_token;
