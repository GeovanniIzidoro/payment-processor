-- +goose Up
CREATE TABLE workspace_access_audit (
    id BIGSERIAL PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    actor_user_id UUID NOT NULL REFERENCES gateway_users(id) ON DELETE RESTRICT,
    subject_user_id UUID NOT NULL REFERENCES gateway_users(id) ON DELETE RESTRICT,
    previous_role TEXT NOT NULL DEFAULT '',
    new_role TEXT NOT NULL CHECK (new_role IN ('admin', 'operator', 'viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX workspace_access_audit_workspace_created_idx
    ON workspace_access_audit(workspace_id, created_at DESC);

-- +goose Down
DROP TABLE workspace_access_audit;
