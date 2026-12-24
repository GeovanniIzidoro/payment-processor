-- +goose Up
CREATE TABLE workspaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    owner_user_id UUID REFERENCES gateway_users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE workspace_memberships (
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES gateway_users(id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'owner' CHECK (role IN ('owner', 'admin', 'operator', 'viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX workspace_memberships_user_idx ON workspace_memberships(user_id, created_at);

INSERT INTO workspaces (name, owner_user_id)
SELECT first_name || ' workspace', id
FROM gateway_users
ORDER BY created_at, id;

INSERT INTO workspace_memberships (workspace_id, user_id, role)
SELECT id, owner_user_id, 'owner'
FROM workspaces
WHERE owner_user_id IS NOT NULL;

-- Preserve data created before tenant ownership existed. Existing data is
-- assigned to the oldest registered user; if no user exists yet, the first
-- registration claims this unowned legacy workspace.
INSERT INTO workspaces (name, owner_user_id)
SELECT 'Legacy workspace', NULL
WHERE NOT EXISTS (SELECT 1 FROM gateway_users);

ALTER TABLE accounts ADD COLUMN workspace_id UUID REFERENCES workspaces(id);
UPDATE accounts
SET workspace_id = COALESCE(
    (SELECT wm.workspace_id
     FROM workspace_memberships wm
     JOIN gateway_users u ON u.id = wm.user_id
     ORDER BY u.created_at, u.id
     LIMIT 1),
    (SELECT id FROM workspaces WHERE owner_user_id IS NULL ORDER BY created_at LIMIT 1)
)
WHERE id <> '00000000-0000-0000-0000-000000000001'::uuid;

ALTER TABLE payments ADD COLUMN workspace_id UUID REFERENCES workspaces(id);
UPDATE payments p
SET workspace_id = COALESCE(a.workspace_id, (
    SELECT wm.workspace_id
    FROM workspace_memberships wm
    JOIN gateway_users u ON u.id = wm.user_id
    ORDER BY u.created_at, u.id
    LIMIT 1
), (SELECT id FROM workspaces WHERE owner_user_id IS NULL ORDER BY created_at LIMIT 1))
FROM accounts a
WHERE a.id = p.account_id;
ALTER TABLE payments ALTER COLUMN workspace_id SET NOT NULL;
CREATE INDEX payments_workspace_created_idx ON payments(workspace_id, created_at DESC);

ALTER TABLE idempotency_keys ADD COLUMN workspace_id UUID REFERENCES workspaces(id);
UPDATE idempotency_keys
SET workspace_id = COALESCE(
    (SELECT wm.workspace_id
     FROM workspace_memberships wm
     JOIN gateway_users u ON u.id = wm.user_id
     ORDER BY u.created_at, u.id
     LIMIT 1),
    (SELECT id FROM workspaces WHERE owner_user_id IS NULL ORDER BY created_at LIMIT 1)
);
ALTER TABLE idempotency_keys ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_pkey;
ALTER TABLE idempotency_keys ADD PRIMARY KEY (workspace_id, key);

ALTER TABLE reviews ADD COLUMN decision_reason TEXT NOT NULL DEFAULT '';

CREATE TABLE review_decision_history (
    id BIGSERIAL PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    payment_id UUID NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    decision TEXT NOT NULL CHECK (decision IN ('approved', 'denied')),
    operator TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX review_decision_history_payment_idx
    ON review_decision_history(workspace_id, payment_id, created_at DESC);

-- +goose Down
DROP TABLE review_decision_history;
ALTER TABLE reviews DROP COLUMN decision_reason;
ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_pkey;
ALTER TABLE idempotency_keys DROP COLUMN workspace_id;
ALTER TABLE idempotency_keys ADD PRIMARY KEY (key);
DROP INDEX payments_workspace_created_idx;
ALTER TABLE payments DROP COLUMN workspace_id;
ALTER TABLE accounts DROP COLUMN workspace_id;
DROP TABLE workspace_memberships;
DROP TABLE workspaces;
