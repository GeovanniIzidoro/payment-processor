package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

type Authorizer struct {
	repo      Repository
	fraud     FraudScorer
	processor PaymentProcessor
	logger    *slog.Logger

	fraudTimeout time.Duration
}

func NewAuthorizer(repo Repository, fraud FraudScorer, processor PaymentProcessor, logger *slog.Logger) *Authorizer {
	return &Authorizer{
		repo:         repo,
		fraud:        fraud,
		processor:    processor,
		logger:       logger,
		fraudTimeout: time.Second,
	}
}

// FraudScorer is the synchronous fraud check port.
type FraudScorer interface {
	Score(ctx context.Context, paymentID string, c domain.Charge) (domain.Decision, error)
}

// PaymentProcessor is the external PSP port. Implementations must be
// idempotent on their side kayed by payment id.
type PaymentProcessor interface {
	Charge(ctx context.Context, paymentID string, c domain.Charge) (ProcessorResult, error)
}

// ProcessorResult is the durable provider identity and status returned by a PSP.
type ProcessorResult struct {
	Reference string
	Status    string
}

type Repository interface {
	FindIdempotencyKey(ctx context.Context, workspaceID, key, requestHash string) (result domain.Result, found bool, conflict bool, err error)
	PersistDecision(ctx context.Context, cmd PersistCommand) error
	EnsureAccountAccess(ctx context.Context, workspaceID, accountID, currency string) error
	CreateAccount(ctx context.Context, workspaceID, ownerName, currency string) (AccountEntry, error)
	ListAccounts(ctx context.Context, workspaceID string, limit int, cursor *Cursor) ([]AccountEntry, error)
	AccountHistory(ctx context.Context, workspaceID, accountID string, limit int) ([]HistoryEntry, error)
	ListReviews(ctx context.Context, workspaceID, status string, limit int, cursor *Cursor) ([]ReviewEntry, error)
	RecentPayments(ctx context.Context, workspaceID string, limit int, cursor *Cursor) ([]PaymentEntry, error)

	DecisionRepository
}

// HistoryEntry is read model row for account history
type HistoryEntry struct {
	PaymentID        string
	AmountCents      int64
	Currency         string
	Status           string
	MerchantCategory string
	ClientIP         string
	OccurredAt       time.Time
}

// PersistCommand carries everything the repository need to commit
type PersistCommand struct {
	PaymentID   string
	Charge      domain.Charge
	Decision    domain.Decision
	Entries     []domain.Entry
	RequestHash string
	Processor   ProcessorResult
}

// PaymentEntry is a read model row for payment attempts
type PaymentEntry struct {
	PaymentID        string
	AccountID        string
	AmountCents      int64
	Currency         string
	Status           string
	RiskScore        float64
	Reasons          []string
	MerchantCategory string
	CreatedAt        time.Time
}

// AccountEntry is the account data shown in the operator console.
type AccountEntry struct {
	AccountID string
	OwnerName string
	Currency  string
	CreatedAt time.Time
}

// ReviewEntry is a read model row for payment reviews
type ReviewEntry struct {
	PaymentID        string
	AccountID        string
	AccountName      string
	AmountCents      int64
	Currency         string
	Status           string
	Report           string
	ReportPTBR       string
	Recommendation   string
	Decision         string
	DecideBy         string
	DecisionReason   string
	DecisionHistory  []DecisionHistoryEntry
	MerchantCategory string
	RiskScore        float64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type DecisionHistoryEntry struct {
	Decision  string
	Operator  string
	Reason    string
	CreatedAt time.Time
}

func (a *Authorizer) History(ctx context.Context, workspaceID, accountID string, limit int) ([]HistoryEntry, error) {
	return a.repo.AccountHistory(ctx, workspaceID, accountID, clampLimit(limit))
}

func (a *Authorizer) Reviews(ctx context.Context, workspaceID, status string, limit int, token string) ([]ReviewEntry, string, error) {
	switch status {
	case "", "pending", "investigating", "resolved", "closed":
	default:
		return nil, "", fmt.Errorf("ledger: unknown review status %q", status)
	}
	cursor, err := DecodeCursor(token)
	if err != nil {
		return nil, "", err
	}
	limit = clampLimit(limit)
	items, err := a.repo.ListReviews(ctx, workspaceID, status, limit+1, cursor)
	if err != nil {
		return nil, "", err
	}
	next, items, err := nextCursor(items, limit, func(item ReviewEntry) Cursor { return Cursor{CreatedAt: item.CreatedAt, ID: item.PaymentID} })
	return items, next, err
}

func (a *Authorizer) Recent(ctx context.Context, workspaceID string, limit int, token string) ([]PaymentEntry, string, error) {
	cursor, err := DecodeCursor(token)
	if err != nil {
		return nil, "", err
	}
	limit = clampLimit(limit)
	items, err := a.repo.RecentPayments(ctx, workspaceID, limit+1, cursor)
	if err != nil {
		return nil, "", err
	}
	next, items, err := nextCursor(items, limit, func(item PaymentEntry) Cursor { return Cursor{CreatedAt: item.CreatedAt, ID: item.PaymentID} })
	return items, next, err
}

func clampLimit(limit int) int {
	if limit <= 0 || limit > 100 {
		return 20
	}
	return limit
}

func (a *Authorizer) Authorize(ctx context.Context, charge domain.Charge) (domain.Result, error) {
	if err := charge.Validate(); err != nil {
		return domain.Result{}, err
	}
	if charge.WorkspaceID == "" {
		return domain.Result{}, domain.ErrMissingWorkspace
	}

	if charge.OccurredAt.IsZero() {
		charge.OccurredAt = time.Now().UTC()
	}

	requestHash := hashCharge(charge)

	stored, found, conflict, err := a.repo.FindIdempotencyKey(ctx, charge.WorkspaceID, charge.IdempotencyKey, requestHash)
	if err != nil {
		return domain.Result{}, err
	}

	if found {
		stored.Replayed = true
		return stored, nil
	}

	if conflict {
		return domain.Result{}, domain.ErrIdempotencyConflict
	}
	if err := a.repo.EnsureAccountAccess(ctx, charge.WorkspaceID, charge.AccountID, charge.Currency); err != nil {
		return domain.Result{}, err
	}

	// Derive the payment identity from the tenant-scoped idempotency key. A
	// retry after a timeout therefore uses the same Stripe idempotency key.
	stableKey := charge.WorkspaceID + "\x00" + charge.IdempotencyKey
	paymentID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(stableKey)).String()
	decision := a.scoreWithBudget(ctx, paymentID, charge)

	var entries []domain.Entry
	processorResult := ProcessorResult{}
	if decision.Status == domain.StatusApproved {
		result, err := a.processor.Charge(ctx, paymentID, charge)
		if err != nil {
			return domain.Result{}, fmt.Errorf("payment processor: %w", err)
		}
		processorResult = result
		entries = domain.EntriesFor(charge)
	}

	cmd := PersistCommand{
		PaymentID:   paymentID,
		Charge:      charge,
		Decision:    decision,
		Entries:     entries,
		RequestHash: requestHash,
		Processor:   processorResult,
	}
	if err := a.repo.PersistDecision(ctx, cmd); err != nil {
		return domain.Result{}, fmt.Errorf("persist decision: %w", err)
	}

	return domain.Result{
		PaymentID: paymentID,
		Decision:  decision,
	}, nil
}

func hashCharge(c domain.Charge) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%d|%s", c.WorkspaceID, c.AccountID, c.CardFingerprint, c.AmountCents, c.Currency)
	return hex.EncodeToString(h.Sum(nil))
}

func (a *Authorizer) scoreWithBudget(ctx context.Context, paymentID string, charge domain.Charge) domain.Decision {
	scoreCtx, cancel := context.WithTimeout(ctx, a.fraudTimeout)
	defer cancel()

	decision, err := a.fraud.Score(scoreCtx, paymentID, charge)
	if err != nil {
		a.logger.Warn("fraud scorer unavailable, routing to manual review",
			slog.String("payment_id", paymentID),
			slog.String("error", err.Error()))
		return domain.Decision{
			Status:   domain.StatusManualReview,
			Reasons:  []string{"fraud_service_unavailable"},
			Degraded: true,
		}
	}
	return decision
}
