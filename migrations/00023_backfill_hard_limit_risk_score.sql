-- +goose Up
-- Older fast-rule manual reviews left risk_score at its zero-value and did
-- not persist the rule reason. Bring those records in line with the rule
-- output so the console does not present them as no-risk payments.
UPDATE payments
SET risk_score = 0.75,
    reasons = array_append(reasons, 'amount_above_hard_limit')
WHERE status = 'manual_review'
  AND amount_cents > 5000000
  AND risk_score = 0
  AND array_position(reasons, 'amount_above_hard_limit') IS NULL;

-- +goose Down
UPDATE payments
SET risk_score = 0,
    reasons = array_remove(reasons, 'amount_above_hard_limit')
WHERE status = 'manual_review'
  AND amount_cents > 5000000
  AND risk_score = 0.75
  AND array_position(reasons, 'amount_above_hard_limit') IS NOT NULL;
