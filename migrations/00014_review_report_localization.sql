-- +goose Up
ALTER TABLE reviews ADD COLUMN report_pt_br TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE reviews DROP COLUMN report_pt_br;
