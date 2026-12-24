-- +goose Up
CREATE TABLE migration_legacy_workspace (
    workspace_id UUID PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE
);

-- +goose StatementBegin
DO $$
DECLARE
    isolation_applied_at TIMESTAMPTZ;
    original_workspace_id UUID;
    legacy_workspace_id UUID;
BEGIN
    -- Migration 10 assigned every pre-existing account to the oldest user's
    -- workspace. Use its application timestamp to distinguish those legacy
    -- records from payments created by that user after isolation was enabled.
    SELECT tstamp INTO isolation_applied_at
    FROM goose_db_version
    WHERE version_id = 10 AND is_applied
    ORDER BY id DESC
    LIMIT 1;
    SELECT wm.workspace_id INTO original_workspace_id
    FROM workspace_memberships wm
    JOIN gateway_users u ON u.id = wm.user_id
    WHERE wm.role = 'owner'
    ORDER BY u.created_at, u.id
    LIMIT 1;

    IF isolation_applied_at IS NOT NULL AND original_workspace_id IS NOT NULL AND EXISTS (
        SELECT 1 FROM accounts
        WHERE id <> '00000000-0000-0000-0000-000000000001'::uuid
          AND workspace_id = original_workspace_id
          AND created_at <= isolation_applied_at
    ) THEN
        INSERT INTO workspaces (name, owner_user_id)
        VALUES ('Legacy data (isolated)', NULL)
        RETURNING id INTO legacy_workspace_id;
        INSERT INTO migration_legacy_workspace (workspace_id) VALUES (legacy_workspace_id);

        UPDATE accounts
        SET workspace_id = legacy_workspace_id
        WHERE id <> '00000000-0000-0000-0000-000000000001'::uuid
          AND workspace_id = original_workspace_id
          AND created_at <= isolation_applied_at;
        UPDATE idempotency_keys
        SET workspace_id = legacy_workspace_id
        WHERE workspace_id = original_workspace_id
          AND created_at <= isolation_applied_at;
        UPDATE payments p
        SET workspace_id = legacy_workspace_id
        FROM accounts a
        WHERE a.id = p.account_id AND a.workspace_id = legacy_workspace_id;
        UPDATE review_decision_history h
        SET workspace_id = legacy_workspace_id
        FROM payments p
        WHERE p.id = h.payment_id AND p.workspace_id = legacy_workspace_id;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
    oldest_workspace_id UUID;
    legacy_workspace_id UUID;
BEGIN
    SELECT workspace_id INTO legacy_workspace_id FROM migration_legacy_workspace LIMIT 1;
    IF legacy_workspace_id IS NOT NULL THEN
        SELECT w.id INTO oldest_workspace_id
        FROM workspaces w
        JOIN workspace_memberships wm ON wm.workspace_id = w.id
        JOIN gateway_users u ON u.id = wm.user_id
        WHERE wm.role = 'owner'
        ORDER BY u.created_at, u.id
        LIMIT 1;
        IF oldest_workspace_id IS NOT NULL THEN
            UPDATE review_decision_history SET workspace_id = oldest_workspace_id WHERE workspace_id = legacy_workspace_id;
            UPDATE payments SET workspace_id = oldest_workspace_id WHERE workspace_id = legacy_workspace_id;
            UPDATE accounts SET workspace_id = oldest_workspace_id WHERE workspace_id = legacy_workspace_id;
            UPDATE idempotency_keys SET workspace_id = oldest_workspace_id WHERE workspace_id = legacy_workspace_id;
        END IF;
        DELETE FROM workspaces WHERE id = legacy_workspace_id;
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE migration_legacy_workspace;
