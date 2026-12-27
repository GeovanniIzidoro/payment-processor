-- +goose Up
ALTER TABLE workspace_invitations ADD COLUMN status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','cancelled','expired'));
ALTER TABLE workspace_invitations ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE workspace_invitations ADD COLUMN delivered_at TIMESTAMPTZ;
UPDATE workspace_invitations SET status='accepted' WHERE accepted_at IS NOT NULL;
DROP INDEX workspace_invitations_active_email_idx;
CREATE UNIQUE INDEX workspace_invitations_active_email_idx ON workspace_invitations(workspace_id, lower(invited_email)) WHERE status='pending';
CREATE TABLE workspace_invitation_audit (
 id BIGSERIAL PRIMARY KEY, invitation_id UUID NOT NULL REFERENCES workspace_invitations(id) ON DELETE CASCADE,
 workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 actor_user_id UUID REFERENCES gateway_users(id) ON DELETE SET NULL,
 event TEXT NOT NULL CHECK(event IN ('sent','resent','accepted','expired','cancelled')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX workspace_invitation_audit_workspace_idx ON workspace_invitation_audit(workspace_id,created_at DESC);
CREATE TABLE auth_email_outbox (
 id BIGSERIAL PRIMARY KEY, invitation_id UUID NOT NULL REFERENCES workspace_invitations(id) ON DELETE CASCADE,
 recipient TEXT NOT NULL, token TEXT NOT NULL, role TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
 available_at TIMESTAMPTZ NOT NULL DEFAULT now(), claimed_at TIMESTAMPTZ, sent_at TIMESTAMPTZ,
 last_error TEXT, created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX auth_email_outbox_ready_idx ON auth_email_outbox(available_at,id) WHERE sent_at IS NULL;
-- +goose Down
DROP TABLE auth_email_outbox;
DROP TABLE workspace_invitation_audit;
DROP INDEX workspace_invitation_audit_workspace_idx;
DROP INDEX workspace_invitations_active_email_idx;
ALTER TABLE workspace_invitations DROP COLUMN delivered_at;
ALTER TABLE workspace_invitations DROP COLUMN updated_at;
ALTER TABLE workspace_invitations DROP COLUMN status;
CREATE UNIQUE INDEX workspace_invitations_active_email_idx ON workspace_invitations(workspace_id,lower(invited_email)) WHERE accepted_at IS NULL;
