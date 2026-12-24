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
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{
		pool: pool,
	}
}

func (r *Repository) FindIdempotencyKey(ctx context.Context, key, requestHash string) (domain.Result, bool, bool, error) {
	var storedHash string
	var responseBody []byte
	err := r.pool.QueryRow(ctx,
		`SELECT request_hash, response_body FROM idempotency_keys WHERE key = $1`,
		key,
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
	paymentEvent, err := json.Marshal(map[string]any{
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
		`INSERT INTO idempotency_keys (key, request_hash, response_body)
		VALUES ($1, $2, $3)
		ON CONFLICT (key) DO NOTHING`,
		cmd.Charge.IdempotencyKey, cmd.RequestHash, resultBody)
	if err != nil {
		return fmt.Errorf("insert idempotency key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("persist decision: idempotency key %q was already stored", cmd.Charge.IdempotencyKey)
	}

	// Ensure both customer and settlement accounts exist so any valid sandbox
	// UUID authorizes on the first attempt even after a clean DB start.
	if _, err := tx.Exec(ctx,
		`INSERT INTO accounts (id, owner_name, currency)
		VALUES ($1, $2, $3)
		ON CONFLICT (id) DO NOTHING`,
		cmd.Charge.AccountID, sandboxAccountName(cmd.Charge.AccountID), currency); err != nil {
		return fmt.Errorf("ensure customer account: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO accounts (id, owner_name, currency)
		VALUES ($1, $2, 'BRL')
		ON CONFLICT (id) DO NOTHING`,
		domain.MerchantSettlementAccount, "merchant settlement"); err != nil {
		return fmt.Errorf("ensure settlement account: %w", err)
	}

	reasons := cmd.Decision.Reasons
	if reasons == nil {
		reasons = []string{}
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO payments (
			id, account_id, card_fingerprint, amount_cents, currency, status,
			risk_score, reasons, client_ip, merchant_category, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		cmd.PaymentID, cmd.Charge.AccountID, cmd.Charge.CardFingerprint,
		cmd.Charge.AmountCents, currency, cmd.Decision.Status,
		cmd.Decision.RiskScore, reasons, cmd.Charge.ClientIP,
		cmd.Charge.MerchantCategory, cmd.Charge.OccurredAt)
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
		`INSERT INTO outbox (topic, key, payload) VALUES ($1, $2, $3)`,
		kafka.TopicPaymentEvents, cmd.PaymentID, paymentEvent); err != nil {
		return fmt.Errorf("insert payment event: %w", err)
	}

	if cmd.Decision.Status == domain.StatusManualReview {
		if _, err := tx.Exec(ctx, `INSERT INTO reviews (payment_id) VALUES ($1)`, cmd.PaymentID); err != nil {
			return fmt.Errorf("insert review: %w", err)
		}

		reviewEvent, err := json.Marshal(map[string]any{
			"payment_id": cmd.PaymentID,
			"step":       "created",
			"detail":     strings.Join(cmd.Decision.Reasons, ", "),
			"at":         cmd.Charge.OccurredAt,
		})
		if err != nil {
			return fmt.Errorf("marshal review event: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO outbox (topic, key, payload) VALUES ($1, $2, $3)`,
			kafka.TopicReviewEvents, cmd.PaymentID, reviewEvent); err != nil {
			return fmt.Errorf("insert review event: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit payment transaction: %w", err)
	}
	return nil
}

func (r *Repository) AccountHistory(ctx context.Context, accountID string, limit int) ([]usecase.HistoryEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, amount_cents, currency, status, merchant_category, client_ip, created_at
		FROM payments
		WHERE account_id = $1
		ORDER BY created_at DESC
		LIMIT $2`,
		accountID, limit)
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

func (r *Repository) CreateAccount(ctx context.Context, ownerName, currency string) (usecase.AccountEntry, error) {
	var account usecase.AccountEntry
	err := r.pool.QueryRow(ctx,
		`INSERT INTO accounts (owner_name, currency)
		VALUES ($1, $2)
		RETURNING id::text, owner_name, currency, created_at`,
		ownerName, currency,
	).Scan(&account.AccountID, &account.OwnerName, &account.Currency, &account.CreatedAt)
	if err != nil {
		return usecase.AccountEntry{}, fmt.Errorf("create account: %w", err)
	}
	return account, nil
}

func (r *Repository) ListAccounts(ctx context.Context, limit int) ([]usecase.AccountEntry, error) {
	// Keep legacy demo accounts available to historical payments, but don't offer them as registered customer accounts.
	rows, err := r.pool.Query(ctx,
		`SELECT id::text, owner_name, currency, created_at
		FROM accounts
		WHERE id NOT IN (
			$1::uuid,
			'00000000-0000-0000-0000-000000000002'::uuid,
			'00000000-0000-0000-0000-000000000003'::uuid
		)
		ORDER BY created_at DESC, id DESC
		LIMIT $2`,
		domain.MerchantSettlementAccount, limit,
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

func (r *Repository) ListReviews(ctx context.Context, status string, limit int) ([]usecase.ReviewEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT rv.payment_id, rv.status, rv.report, rv.recommendation, rv.decision,
			rv.decided_by, p.account_id, a.owner_name, p.amount_cents, p.currency,
			p.merchant_category, p.risk_score, rv.created_at, rv.updated_at
		FROM reviews rv
		JOIN payments p ON p.id = rv.payment_id
		JOIN accounts a ON a.id = p.account_id
		WHERE $1 = '' OR rv.status = $1
		ORDER BY rv.created_at DESC
		LIMIT $2`,
		status, limit)
	if err != nil {
		return nil, fmt.Errorf("query reviews: %w", err)
	}
	defer rows.Close()

	reviews := make([]usecase.ReviewEntry, 0)
	for rows.Next() {
		var review usecase.ReviewEntry
		if err := rows.Scan(
			&review.PaymentID, &review.Status, &review.Report, &review.Recommendation,
			&review.Decision, &review.DecideBy, &review.AccountID, &review.AccountName, &review.AmountCents,
			&review.Currency, &review.MerchantCategory, &review.RiskScore,
			&review.CreatedAt, &review.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan review: %w", err)
		}
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read reviews: %w", err)
	}
	return reviews, nil
}

func (r *Repository) RecentPayments(ctx context.Context, limit int) ([]usecase.PaymentEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, account_id, amount_cents, currency, status, risk_score,
			reasons, merchant_category, created_at
		FROM payments
		ORDER BY created_at DESC
		LIMIT $1`,
		limit)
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
