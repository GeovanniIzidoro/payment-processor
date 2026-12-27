-- +goose Up
CREATE INDEX payments_workspace_created_id_idx ON payments (workspace_id, created_at DESC, id DESC);
CREATE INDEX accounts_workspace_created_id_idx ON accounts (workspace_id, created_at DESC, id DESC);
CREATE INDEX reviews_created_payment_id_idx ON reviews (created_at DESC, payment_id DESC);

-- +goose Down
DROP INDEX reviews_created_payment_id_idx;
DROP INDEX accounts_workspace_created_id_idx;
DROP INDEX payments_workspace_created_id_idx;
