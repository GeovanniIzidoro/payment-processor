package usecase

import (
	"context"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

type ReviewCase struct {
	PaymentID        string
	ReviewStatus     string
	Recommendation   string
	AccountID        string
	CardFingerprint  string
	AmountCents      int64
	Currency         string
	MerchantCategory string
	ClientIP         string
}

type DecisionCommand struct {
	PaymentID string
	Decision  string
	Operator  string
	Entries   []domain.Entry
	DecideAt  time.Time
}

type DecisionResult struct {
	PaymentID              string
	Status                 string
	FollowedRecommendation bool
}

type DecisionRepository interface {
	ReviewCase(ctx context.Context) (c ReviewCase, found bool, err error)

	ApplyDecision(ctx context.Context, cmd DecisionCommand) (applied bool, err error)
}
