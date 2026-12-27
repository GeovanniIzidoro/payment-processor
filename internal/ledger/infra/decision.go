// Package infra implements the ledger ports against Postgres, Kafka
// and the external payment processor.
package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/kafka"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

func (r *Repository) ReviewCase(ctx context.Context, workspaceID, paymentID string) (usecase.ReviewCase, bool, error) {
	var c usecase.ReviewCase
	err := r.pool.QueryRow(ctx,
		`SELECT rv.payment_id, rv.status, rv.recommendation,
			p.account_id, p.card_fingerprint, p.amount_cents,
			p.currency, p.merchant_category, p.client_ip
	FROM reviews rv
	JOIN payments p ON p.id = rv.payment_id
	WHERE p.workspace_id = $1 AND rv.payment_id = $2`, workspaceID, paymentID).
		Scan(&c.PaymentID, &c.ReviewStatus, &c.Recommendation,
			&c.AccountID, &c.CardFingerprint, &c.AmountCents,
			&c.Currency, &c.MerchantCategory, &c.ClientIP)
	if errors.Is(err, pgx.ErrNoRows) {
		return usecase.ReviewCase{}, false, nil
	}
	if err != nil {
		return usecase.ReviewCase{}, false, fmt.Errorf("query review case: %w", err)
	}
	return c, true, nil
}

func (r *Repository) ApplyDecision(ctx context.Context, cmd usecase.DecisionCommand) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	tag, err := tx.Exec(ctx,
		`UPDATE reviews
		SET status = 'closed', decision = $3, decided_by = $4,
			decision_reason = $5, decided_at = $6, updated_at = now()
		WHERE payment_id = $2 AND status <> 'closed'
		  AND EXISTS (SELECT 1 FROM payments p WHERE p.id = reviews.payment_id AND p.workspace_id = $1)`,
		cmd.WorkspaceID, cmd.PaymentID, cmd.Decision, cmd.Operator, cmd.Reason, cmd.DecideAt)
	if err != nil {
		return false, fmt.Errorf("update review case: %w", err)
	}

	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO review_decision_history (workspace_id, payment_id, decision, operator, reason, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, cmd.WorkspaceID, cmd.PaymentID, cmd.Decision, cmd.Operator, cmd.Reason, cmd.DecideAt); err != nil {
		return false, fmt.Errorf("insert decision history: %w", err)
	}

	_, err = tx.Exec(ctx,
		`UPDATE payments SET status = $2,
			processor_state = CASE WHEN $2 = 'approved' THEN 'succeeded' ELSE 'not_charged' END,
			processor_reference = CASE WHEN $2 = 'approved' THEN NULLIF($3, '') ELSE NULL END,
			processor_status = CASE WHEN $2 = 'approved' THEN NULLIF($4, '') ELSE NULL END
		 WHERE id = $1 AND status = 'manual_review'`,
		cmd.PaymentID, cmd.Decision, cmd.Processor.Reference, cmd.Processor.Status)
	if err != nil {
		return false, fmt.Errorf("update payment: %w", err)
	}

	for _, e := range cmd.Entries {
		_, err = tx.Exec(ctx,
			`INSERT INTO ledger_entries (payment_id, account_id, direction, amount_cents)
			VALUES ($1, $2, $3, $4)`,
			cmd.PaymentID, e.AccountID, e.Direction, e.AmountCents)
		if err != nil {
			return false, fmt.Errorf("insert ledger entry: %w", err)
		}
	}

	paymentEvent, err := r.decisionPaymentEvent(ctx, tx, cmd)
	if err != nil {
		return false, fmt.Errorf("generate payment event: %w", err)
	}

	paymentEventID := uuid.New()
	var paymentPayload map[string]any
	if err := json.Unmarshal(paymentEvent, &paymentPayload); err != nil {
		return false, fmt.Errorf("decode payment event for event id: %w", err)
	}
	paymentPayload["event_id"] = paymentEventID.String()
	paymentEvent, err = json.Marshal(paymentPayload)
	if err != nil {
		return false, fmt.Errorf("marshal payment event with event id: %w", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO outbox (event_id, topic, key, payload) VALUES ($1, $2, $3, $4)`,
		paymentEventID, kafka.TopicPaymentEvents, cmd.PaymentID, paymentEvent)
	if err != nil {
		return false, fmt.Errorf("insert payment event: %w", err)
	}

	reviewEventID := uuid.New()
	step, err := json.Marshal(map[string]any{
		"event_version": 1,
		"event_id":      reviewEventID.String(),
		"workspace_id":  cmd.WorkspaceID,
		"payment_id":    cmd.PaymentID,
		"step":          "human_decision",
		"detail":        fmt.Sprintf("%s by %s", cmd.Decision, cmd.Operator),
		"at":            cmd.DecideAt,
		"reason":        cmd.Reason,
		"traceparent":   traceparent(ctx),
	})
	if err != nil {
		return false, fmt.Errorf("marshal decision step: %w", err)
	}

	if _, err = tx.Exec(ctx,
		`INSERT INTO outbox (event_id, topic, key, payload) VALUES ($1, $2, $3, $4)`,
		reviewEventID, kafka.TopicReviewEvents, cmd.PaymentID, step); err != nil {
		return false, fmt.Errorf("insert payment step: %w", err)
	}

	return true, tx.Commit(ctx)
}

func (r *Repository) decisionPaymentEvent(ctx context.Context, tx pgx.Tx, cmd usecase.DecisionCommand) ([]byte, error) {
	var event map[string]any
	row := tx.QueryRow(ctx, `SELECT workspace_id::text, account_id, amount_cents, currency, risk_score, client_ip, merchant_category FROM payments WHERE id = $1 AND workspace_id = $2`, cmd.PaymentID, cmd.WorkspaceID)

	var workspaceID, accountID, currency, clientIP, mcc string
	var amountCents int64
	var riskScore float64
	if err := row.Scan(&workspaceID, &accountID, &amountCents, &currency, &riskScore, &clientIP, &mcc); err != nil {
		return nil, fmt.Errorf("load payment: %w", err)
	}

	event = map[string]any{
		"workspace_id":      workspaceID,
		"payment_id":        cmd.PaymentID,
		"account_id":        accountID,
		"amount_cents":      amountCents,
		"currency":          currency,
		"status":            cmd.Decision,
		"risk_score":        riskScore,
		"reasons":           []string{"human_decision:" + cmd.Operator},
		"client_ip":         clientIP,
		"merchant_category": mcc,
		"occurred_at":       cmd.DecideAt,
		"traceparent":       traceparent(ctx),
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("marshal event: %w", err)
	}

	return payload, nil
}

func traceparent(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier.Get("traceparent")
}
