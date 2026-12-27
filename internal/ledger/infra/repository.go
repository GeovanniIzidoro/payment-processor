package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/kafka"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{
		pool: pool,
	}
}

func (r *Repository) FindIdempotencyKey(ctx context.Context, workspaceID, key, requestHash string) (domain.Result, bool, bool, error) {
	var storedHash string
	var responseBody []byte
	err := r.pool.QueryRow(ctx,
		`SELECT request_hash, response_body FROM idempotency_keys WHERE workspace_id = $1 AND key = $2`,
		workspaceID, key,
	).Scan(&storedHash, &responseBody)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Result{}, false, false, nil
	}
	if err != nil {
		return domain.Result{}, false, false, fmt.Errorf("query idempotency key: %w", err)
	}
	if storedHash != requestHash {
		return domain.Result{}, false, true, nil
	}

	var result domain.Result
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return domain.Result{}, false, false, fmt.Errorf("decode idempotency response: %w", err)
	}
	return result, true, false, nil
}

func (r *Repository) PersistDecision(ctx context.Context, cmd usecase.PersistCommand) error {
	if _, err := uuid.Parse(cmd.Charge.AccountID); err != nil {
		return domain.ErrInvalidAccountID
	}
	currency := strings.ToUpper(strings.TrimSpace(cmd.Charge.Currency))
	if len(currency) != 3 {
		return domain.ErrInvalidCurrency
	}

	resultBody, err := json.Marshal(domain.Result{
		PaymentID: cmd.PaymentID,
		Decision:  cmd.Decision,
	})
	if err != nil {
		return fmt.Errorf("marshal idempotency response: %w", err)
	}
	traceCarrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, traceCarrier)
	paymentEventID := uuid.New()
	paymentEvent, err := json.Marshal(map[string]any{
		"event_version":     1,
		"event_id":          paymentEventID.String(),
		"workspace_id":      cmd.Charge.WorkspaceID,
		"payment_id":        cmd.PaymentID,
		"account_id":        cmd.Charge.AccountID,
		"amount_cents":      cmd.Charge.AmountCents,
		"currency":          currency,
		"status":            cmd.Decision.Status,
		"risk_score":        cmd.Decision.RiskScore,
		"reasons":           cmd.Decision.Reasons,
		"client_ip":         cmd.Charge.ClientIP,
		"merchant_category": cmd.Charge.MerchantCategory,
		"occurred_at":       cmd.Charge.OccurredAt,
		"traceparent":       traceCarrier.Get("traceparent"),
	})
	if err != nil {
		return fmt.Errorf("marshal payment event: %w", err)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin payment transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	tag, err := tx.Exec(ctx,
		`INSERT INTO idempotency_keys (workspace_id, key, request_hash, response_body)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id, key) DO NOTHING`,
		cmd.Charge.WorkspaceID, cmd.Charge.IdempotencyKey, cmd.RequestHash, resultBody)
	if err != nil {
		return fmt.Errorf("insert idempotency key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("persist decision: idempotency key %q was already stored", cmd.Charge.IdempotencyKey)
	}

	// Ensure both customer and settlement accounts exist so any valid sandbox
	// UUID authorizes on the first attempt even after a clean DB start.
	if _, err := tx.Exec(ctx,
		`INSERT INTO accounts (id, owner_name, currency, workspace_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO NOTHING`,
		cmd.Charge.AccountID, sandboxAccountName(cmd.Charge.AccountID), currency, cmd.Charge.WorkspaceID); err != nil {
		return fmt.Errorf("ensure customer account: %w", err)
	}
	var accountWorkspaceID string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(workspace_id::text, '') FROM accounts WHERE id = $1`, cmd.Charge.AccountID).Scan(&accountWorkspaceID); err != nil {
		return fmt.Errorf("verify customer account workspace: %w", err)
	}
	if accountWorkspaceID != cmd.Charge.WorkspaceID {
		return domain.ErrAccountWorkspaceMismatch
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO accounts (id, owner_name, currency, workspace_id)
		VALUES ($1, $2, 'BRL', NULL)
		-- Merchant settlement is a shared internal ledger account, not a customer account.
		ON CONFLICT (id) DO NOTHING`,
		domain.MerchantSettlementAccount, "merchant settlement"); err != nil {
		return fmt.Errorf("ensure settlement account: %w", err)
	}

	reasons := cmd.Decision.Reasons
	if reasons == nil {
		reasons = []string{}
	}
	processorState := "not_charged"
	if cmd.Decision.Status == domain.StatusApproved {
		processorState = "succeeded"
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO payments (
			id, account_id, workspace_id, card_fingerprint, amount_cents, currency, status,
			risk_score, reasons, client_ip, merchant_category, created_at, processor_state,
			processor_reference, processor_status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NULLIF($14, ''), NULLIF($15, ''))`,
		cmd.PaymentID, cmd.Charge.AccountID, cmd.Charge.WorkspaceID, cmd.Charge.CardFingerprint,
		cmd.Charge.AmountCents, currency, cmd.Decision.Status,
		cmd.Decision.RiskScore, reasons, cmd.Charge.ClientIP,
		cmd.Charge.MerchantCategory, cmd.Charge.OccurredAt, processorState,
		cmd.Processor.Reference, cmd.Processor.Status)
	if err != nil {
		return fmt.Errorf("insert payment: %w", err)
	}

	for _, entry := range cmd.Entries {
		_, err := tx.Exec(ctx,
			`INSERT INTO ledger_entries (payment_id, account_id, direction, amount_cents)
			VALUES ($1, $2, $3, $4)`,
			cmd.PaymentID, entry.AccountID, entry.Direction, entry.AmountCents)
		if err != nil {
			return fmt.Errorf("insert ledger entry: %w", err)
		}
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO outbox (event_id, topic, key, payload) VALUES ($1, $2, $3, $4)`,
		paymentEventID, kafka.TopicPaymentEvents, cmd.PaymentID, paymentEvent); err != nil {
		return fmt.Errorf("insert payment event: %w", err)
	}

	if cmd.Decision.Status == domain.StatusManualReview {
		if _, err := tx.Exec(ctx, `INSERT INTO reviews (payment_id) VALUES ($1)`, cmd.PaymentID); err != nil {
			return fmt.Errorf("insert review: %w", err)
		}

		reviewEventID := uuid.New()
		reviewEvent, err := json.Marshal(map[string]any{
			"event_version": 1,
			"event_id":      reviewEventID.String(),
			"workspace_id":  cmd.Charge.WorkspaceID,
			"payment_id":    cmd.PaymentID,
			"step":          "created",
			"detail":        strings.Join(cmd.Decision.Reasons, ", "),
			"at":            cmd.Charge.OccurredAt,
			"traceparent":   traceCarrier.Get("traceparent"),
		})
		if err != nil {
			return fmt.Errorf("marshal review event: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO outbox (event_id, topic, key, payload) VALUES ($1, $2, $3, $4)`,
			reviewEventID, kafka.TopicReviewEvents, cmd.PaymentID, reviewEvent); err != nil {
			return fmt.Errorf("insert review event: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit payment transaction: %w", err)
	}
	return nil
}

// EnsureAccountAccess creates a sandbox account on first use, or verifies that
// an existing account belongs to the caller's workspace before any PSP charge.
func (r *Repository) EnsureAccountAccess(ctx context.Context, workspaceID, accountID, currency string) error {
	if _, err := uuid.Parse(accountID); err != nil {
		return domain.ErrInvalidAccountID
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if len(currency) != 3 {
		return domain.ErrInvalidCurrency
	}
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO accounts (id, owner_name, currency, workspace_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO NOTHING
	`, accountID, sandboxAccountName(accountID), currency, workspaceID); err != nil {
		return fmt.Errorf("ensure sandbox account: %w", err)
	}
	var accountWorkspaceID string
	if err := r.pool.QueryRow(ctx, `SELECT COALESCE(workspace_id::text, '') FROM accounts WHERE id = $1`, accountID).Scan(&accountWorkspaceID); err != nil {
		return fmt.Errorf("load account workspace: %w", err)
	}
	if accountWorkspaceID != workspaceID {
		return domain.ErrAccountWorkspaceMismatch
	}
	return nil
}

func (r *Repository) AccountHistory(ctx context.Context, workspaceID, accountID string, limit int) ([]usecase.HistoryEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, amount_cents, currency, status, merchant_category, client_ip, created_at
		FROM payments
		WHERE workspace_id = $1 AND account_id = $2
		ORDER BY created_at DESC
		LIMIT $3`,
		workspaceID, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("query account history: %w", err)
	}
	defer rows.Close()

	entries := make([]usecase.HistoryEntry, 0)
	for rows.Next() {
		var entry usecase.HistoryEntry
		if err := rows.Scan(
			&entry.PaymentID, &entry.AmountCents, &entry.Currency, &entry.Status,
			&entry.MerchantCategory, &entry.ClientIP, &entry.OccurredAt,
		); err != nil {
			return nil, fmt.Errorf("scan account history: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read account history: %w", err)
	}
	return entries, nil
}

func (r *Repository) CreateAccount(ctx context.Context, workspaceID, ownerName, currency string) (usecase.AccountEntry, error) {
	var account usecase.AccountEntry
	err := r.pool.QueryRow(ctx,
		`INSERT INTO accounts (owner_name, currency, workspace_id)
		VALUES ($1, $2, $3)
		RETURNING id::text, owner_name, currency, created_at`,
		ownerName, currency, workspaceID,
	).Scan(&account.AccountID, &account.OwnerName, &account.Currency, &account.CreatedAt)
	if err != nil {
		return usecase.AccountEntry{}, fmt.Errorf("create account: %w", err)
	}
	return account, nil
}

func (r *Repository) ListAccounts(ctx context.Context, workspaceID string, limit int, cursor *usecase.Cursor) ([]usecase.AccountEntry, error) {
	// Keep legacy demo accounts available to historical payments, but don't offer them as registered customer accounts.
	rows, err := r.pool.Query(ctx,
		`SELECT id::text, owner_name, currency, created_at
		FROM accounts
		WHERE workspace_id = $2 AND id NOT IN (
			$1::uuid,
			'00000000-0000-0000-0000-000000000002'::uuid,
			'00000000-0000-0000-0000-000000000003'::uuid
		)
		AND ($3::timestamptz IS NULL OR (created_at, id) < ($3::timestamptz, $4::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $5`,
		domain.MerchantSettlementAccount, workspaceID, cursorTime(cursor), cursorID(cursor), limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()

	accounts := make([]usecase.AccountEntry, 0)
	for rows.Next() {
		var account usecase.AccountEntry
		if err := rows.Scan(&account.AccountID, &account.OwnerName, &account.Currency, &account.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan account: %w", err)
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	return accounts, nil
}

func (r *Repository) ListReviews(ctx context.Context, workspaceID, status string, limit int, cursor *usecase.Cursor) ([]usecase.ReviewEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT rv.payment_id, rv.status, rv.report, rv.report_pt_br, rv.recommendation, rv.decision,
			rv.decided_by, rv.decision_reason, p.account_id, a.owner_name, p.amount_cents, p.currency,
			p.merchant_category, p.risk_score, rv.created_at, rv.updated_at,
			COALESCE((SELECT jsonb_agg(jsonb_build_object(
				'decision', h.decision, 'operator', h.operator, 'reason', h.reason, 'created_at', h.created_at
			) ORDER BY h.created_at, h.id)
			FROM review_decision_history h
			WHERE h.workspace_id = $1 AND h.payment_id = rv.payment_id), '[]'::jsonb)
		FROM reviews rv
		JOIN payments p ON p.id = rv.payment_id
		JOIN accounts a ON a.id = p.account_id
		WHERE p.workspace_id = $1 AND ($2 = '' OR rv.status = $2)
		AND ($3::timestamptz IS NULL OR (rv.created_at, rv.payment_id) < ($3::timestamptz, $4::uuid))
		ORDER BY rv.created_at DESC, rv.payment_id DESC
		LIMIT $5`,
		workspaceID, status, cursorTime(cursor), cursorID(cursor), limit)
	if err != nil {
		return nil, fmt.Errorf("query reviews: %w", err)
	}
	defer rows.Close()

	reviews := make([]usecase.ReviewEntry, 0)
	for rows.Next() {
		var review usecase.ReviewEntry
		var historyJSON []byte
		if err := rows.Scan(
			&review.PaymentID, &review.Status, &review.Report, &review.ReportPTBR, &review.Recommendation,
			&review.Decision, &review.DecideBy, &review.DecisionReason, &review.AccountID, &review.AccountName, &review.AmountCents,
			&review.Currency, &review.MerchantCategory, &review.RiskScore,
			&review.CreatedAt, &review.UpdatedAt, &historyJSON,
		); err != nil {
			return nil, fmt.Errorf("scan review: %w", err)
		}
		if err := json.Unmarshal(historyJSON, &review.DecisionHistory); err != nil {
			return nil, fmt.Errorf("decode review decision history: %w", err)
		}
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read reviews: %w", err)
	}
	return reviews, nil
}

func (r *Repository) RecentPayments(ctx context.Context, workspaceID string, limit int, cursor *usecase.Cursor) ([]usecase.PaymentEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, account_id, amount_cents, currency, status, risk_score,
			reasons, merchant_category, created_at
		FROM payments
		WHERE workspace_id = $1
		AND ($2::timestamptz IS NULL OR (created_at, id) < ($2::timestamptz, $3::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $4`,
		workspaceID, cursorTime(cursor), cursorID(cursor), limit)
	if err != nil {
		return nil, fmt.Errorf("query recent payments: %w", err)
	}
	defer rows.Close()

	payments := make([]usecase.PaymentEntry, 0)
	for rows.Next() {
		var payment usecase.PaymentEntry
		if err := rows.Scan(
			&payment.PaymentID, &payment.AccountID, &payment.AmountCents,
			&payment.Currency, &payment.Status, &payment.RiskScore, &payment.Reasons,
			&payment.MerchantCategory, &payment.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan recent payment: %w", err)
		}
		payments = append(payments, payment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read recent payments: %w", err)
	}
	return payments, nil
}

func sandboxAccountName(accountID string) string {
	if len(accountID) >= 4 {
		return "account-" + accountID[len(accountID)-4:]
	}
	return "account"
}

func cursorTime(cursor *usecase.Cursor) any {
	if cursor == nil {
		return nil
	}
	return cursor.CreatedAt
}

func cursorID(cursor *usecase.Cursor) any {
	if cursor == nil {
		return nil
	}
	return cursor.ID
}
