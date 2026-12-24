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
	Charge(ctx context.Context, paymentID string, c domain.Charge) error
}

type Repository interface {
	FindIdempotencyKey(ctx context.Context, key, requestHash string) (result domain.Result, found bool, conflict bool, err error)
	PersistDecision(ctx context.Context, cmd PersistCommand) error
	CreateAccount(ctx context.Context, ownerName, currency string) (AccountEntry, error)
	ListAccounts(ctx context.Context, limit int) ([]AccountEntry, error)
	AccountHistory(ctx context.Context, accountID string, limit int) ([]HistoryEntry, error)
	ListReviews(ctx context.Context, status string, limit int) ([]ReviewEntry, error)
	RecentPayments(ctx context.Context, limit int) ([]PaymentEntry, error)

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
	Recommendation   string
	Decision         string
	DecideBy         string
	MerchantCategory string
	RiskScore        float64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (a *Authorizer) History(ctx context.Context, accountID string, limit int) ([]HistoryEntry, error) {
	return a.repo.AccountHistory(ctx, accountID, clampLimit(limit))
}

func (a *Authorizer) Reviews(ctx context.Context, status string, limit int) ([]ReviewEntry, error) {
	switch status {
	case "", "pending", "investigating", "resolved", "closed":
	default:
		return nil, fmt.Errorf("ledger: unknown review status %q", status)
	}
	return a.repo.ListReviews(ctx, status, clampLimit(limit))
}

func (a *Authorizer) Recent(ctx context.Context, limit int) ([]PaymentEntry, error) {
	return a.repo.RecentPayments(ctx, clampLimit(limit))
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

	if charge.OccurredAt.IsZero() {
		charge.OccurredAt = time.Now().UTC()
	}

	requestHash := hashCharge(charge)

	stored, found, conflict, err := a.repo.FindIdempotencyKey(ctx, charge.IdempotencyKey, requestHash)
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

	paymentID := uuid.NewString()
	decision := a.scoreWithBudget(ctx, paymentID, charge)

	var entries []domain.Entry
	if decision.Status == domain.StatusApproved {
		if err := a.processor.Charge(ctx, paymentID, charge); err != nil {
			return domain.Result{}, fmt.Errorf("payment processor: %w", err)
		}
		entries = domain.EntriesFor(charge)
	}

	cmd := PersistCommand{
		PaymentID:   paymentID,
		Charge:      charge,
		Decision:    decision,
		Entries:     entries,
		RequestHash: requestHash,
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
	_, _ = fmt.Fprintf(h, "%s|%s|%d|%s", c.AccountID, c.CardFingerprint, c.AmountCents, c.Currency)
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
