-- +goose Up
ALTER TABLE gateway_users ADD COLUMN active_workspace_id UUID REFERENCES workspaces(id) ON DELETE SET NULL;
UPDATE gateway_users u SET active_workspace_id = (
    SELECT wm.workspace_id FROM workspace_memberships wm
    JOIN workspaces w ON w.id = wm.workspace_id
    WHERE wm.user_id = u.id
    ORDER BY CASE wm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'operator' THEN 2 ELSE 3 END, w.created_at, w.id
    LIMIT 1
);

CREATE TABLE workspace_invitations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    invited_email TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'operator', 'viewer')),
    token_hash BYTEA NOT NULL UNIQUE,
    created_by UUID NOT NULL REFERENCES gateway_users(id) ON DELETE RESTRICT,
    expires_at TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX workspace_invitations_active_email_idx
    ON workspace_invitations(workspace_id, lower(invited_email)) WHERE accepted_at IS NULL;
CREATE INDEX workspace_invitations_token_expiry_idx
    ON workspace_invitations(token_hash, expires_at) WHERE accepted_at IS NULL;

-- +goose Down
DROP TABLE workspace_invitations;
ALTER TABLE gateway_users DROP COLUMN active_workspace_id;
