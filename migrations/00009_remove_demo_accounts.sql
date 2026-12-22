-- +goose Up
DELETE FROM accounts
WHERE id IN (
    '00000000-0000-0000-0000-000000000001',
    '00000000-0000-0000-0000-000000000002',
    '00000000-0000-0000-0000-000000000003'
)
AND NOT EXISTS (
    SELECT 1 FROM payments WHERE payments.account_id = accounts.id
)
AND NOT EXISTS (
    SELECT 1 FROM ledger_entries WHERE ledger_entries.account_id = accounts.id
);

-- +goose Down
INSERT INTO accounts (id, owner_name) VALUES
    ('00000000-0000-0000-0000-000000000001', 'merchant settlement'),
    ('00000000-0000-0000-0000-000000000002', 'alice'),
    ('00000000-0000-0000-0000-000000000003', 'bob')
ON CONFLICT (id) DO NOTHING;
