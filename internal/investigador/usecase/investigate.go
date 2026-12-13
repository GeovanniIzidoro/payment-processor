package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

type Advisor interface {
	Investigate(ctx context.Context, c domain.PaymentCase) (domain.Report, error)
}

type ReviewRepository interface {
	MarkInvestigating(ctx context.Context, paymentID string) error
	Resolve(ctx context.Context, paymentID string, report, recommendation string) error
}

type ProgressPublisher interface {
	Publish(ctx context.Context, step domain.ProgressStep) error
}

type Notifier interface {
	Notify(ctx context.Context, report domain.Report) error
}

type Investigator struct {
	advisor   Advisor
	reviews   ReviewRepository
	progress  ProgressPublisher
	notifiers []Notifier
	logger    *slog.Logger
}

func NewInvestigator(advisor Advisor, reviews ReviewRepository, progress ProgressPublisher, notifiers []Notifier, logger *slog.Logger) *Investigator {
	return &Investigator{
		advisor:   advisor,
		reviews:   reviews,
		progress:  progress,
		notifiers: notifiers,
		logger:    logger,
	}
}

func (inv *Investigator) Handle(ctx context.Context, c domain.PaymentCase) error {
	if c.Status != "manual_review" {
		return nil
	}

	inv.step(ctx, c.PaymentID, "investigation_started",
		fmt.Sprintf("amount %d %s at merchant category %s", c.AmountCents, c.Currency, c.MerchantCategory))

	if err := inv.reviews.MarkInvestigating(ctx, c.PaymentID); err != nil {
		return fmt.Errorf("mark payment as investigating: %w", err)
	}

	report, err := inv.advisor.Investigate(ctx, c)
	if err != nil {
		return fmt.Errorf("investigate payment: %w", err)
	}

	for _, entry := range report.ToolTranscript {
		inv.step(ctx, c.PaymentID, "tool_call", entry)
	}

	if err := inv.reviews.Resolve(ctx, c.PaymentID, report.Summary, report.Recommendation); err != nil {
		return fmt.Errorf("resolve review: %w", err)
	}

	inv.step(ctx, c.PaymentID, "investigation_completed", fmt.Sprintf(
		"recommendation: %s", report.Recommendation))

	for _, n := range inv.notifiers {
		if err := n.Notify(ctx, report); err != nil {
			inv.logger.Error("failed to notify", slog.Any("error", err))
		}
	}

	return nil
}

func (inv *Investigator) step(ctx context.Context, paymentID string, step string, detail string) {
	err := inv.progress.Publish(ctx, domain.ProgressStep{PaymentID: paymentID, Step: step, Detail: detail, At: time.Now().UTC()})
	if err != nil {
		inv.logger.Error("failed to publish progress step", slog.String("paymentID", paymentID), slog.String("step", step), slog.String("detail", detail), slog.Any("error", err))
	}
}
