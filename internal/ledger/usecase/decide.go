package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

// Decision errors surface to rhe transport layer.
var (
	ErrReviewNotFound        = errors.New("ledger: review not found")
	ErrReviewAlreadyDecided  = errors.New("ledger: review already decided")
	ErrInvalidDecision       = errors.New("ledger: decision must be approved or denied")
	ErrInvalidDecisionReason = errors.New("ledger: decision reason is required and must be at most 500 characters")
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
	WorkspaceID string
	PaymentID   string
	Decision    string
	Operator    string
	Reason      string
	Entries     []domain.Entry
	Processor   ProcessorResult
	DecideAt    time.Time
}

type DecisionResult struct {
	PaymentID              string
	Status                 string
	FollowedRecommendation bool
}

type DecisionRepository interface {
	ReviewCase(ctx context.Context, workspaceID, paymentID string) (c ReviewCase, found bool, err error)

	ApplyDecision(ctx context.Context, cmd DecisionCommand) (applied bool, err error)
}

// DecideReview applies the human decision to a manual review case.
// Approvals charge the processor and write balanced entries, exactly
// like a straight approval would have done.
func (a *Authorizer) DecideReview(ctx context.Context, workspaceID, paymentID, decision, operator, reason string) (DecisionResult, error) {
	if decision != domain.StatusApproved && decision != domain.StatusDenied {
		return DecisionResult{}, ErrInvalidDecision
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return DecisionResult{}, ErrInvalidDecisionReason
	}
	if operator == "" {
		operator = "unknown"
	}

	c, found, err := a.repo.ReviewCase(ctx, workspaceID, paymentID)
	if err != nil {
		return DecisionResult{}, fmt.Errorf("load review: %w", err)
	}
	if !found {
		return DecisionResult{}, ErrReviewNotFound
	}
	if c.ReviewStatus == "closed" {
		return DecisionResult{}, ErrReviewAlreadyDecided
	}

	charge := domain.Charge{
		WorkspaceID:      workspaceID,
		AccountID:        c.AccountID,
		AmountCents:      c.AmountCents,
		Currency:         c.Currency,
		MerchantCategory: c.MerchantCategory,
		ClientIP:         c.ClientIP,
		CardFingerprint:  c.CardFingerprint,
	}

	var entries []domain.Entry
	processorResult := ProcessorResult{}
	if decision == domain.StatusApproved {
		result, err := a.processor.Charge(ctx, paymentID, charge)
		if err != nil {
			return DecisionResult{}, fmt.Errorf("payment processor: %w", err)
		}
		processorResult = result
		entries = domain.EntriesFor(charge)
		if !domain.Balanced(entries) {
			return DecisionResult{}, fmt.Errorf("payment processor: balance mismatch")
		}
	}

	applied, err := a.repo.ApplyDecision(ctx, DecisionCommand{
		WorkspaceID: workspaceID,
		PaymentID:   paymentID,
		Decision:    decision,
		Operator:    operator,
		Reason:      reason,
		Entries:     entries,
		Processor:   processorResult,
		DecideAt:    time.Now().UTC(),
	})
	if err != nil {
		return DecisionResult{}, fmt.Errorf("apply decision: %w", err)
	}
	if !applied {
		return DecisionResult{}, ErrReviewAlreadyDecided
	}

	a.logger.Info("review decided",
		slog.String("payment_id", paymentID),
		slog.String("decision", decision),
		slog.String("operator", operator),
		slog.String("recommendation", c.Recommendation))

	return DecisionResult{
		PaymentID:              paymentID,
		Status:                 decision,
		FollowedRecommendation: decision == recommendationToStatus(c.Recommendation),
	}, nil
}

func recommendationToStatus(recommendation string) string {
	switch recommendation {
	case "approve":
		return domain.StatusApproved
	case "deny":
		return domain.StatusDenied
	default:
		return ""
	}
}
