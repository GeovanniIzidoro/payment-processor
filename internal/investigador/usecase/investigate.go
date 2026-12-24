package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/huncoding/payment-processor-course/internal/investigador/contextdata"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
)

type Advisor interface {
	Investigate(ctx context.Context, c domain.PaymentCase) (domain.Report, error)
}

type ReviewRepository interface {
	MarkInvestigating(ctx context.Context, workspaceID, paymentID string) (bool, error)
	Resolve(ctx context.Context, workspaceID, paymentID string, report, reportPTBR, recommendation string) error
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
	ctx, span := otel.Tracer("investigator").Start(ctx, "investigator.handle")
	defer span.End()
	span.SetAttributes(attribute.String("payment.id", c.PaymentID), attribute.String("workspace.id", c.WorkspaceID))
	ctx = contextdata.WithWorkspaceID(ctx, c.WorkspaceID)
	if c.Status != "manual_review" {
		return nil
	}

	inv.step(ctx, c.WorkspaceID, c.PaymentID, "investigation_started",
		fmt.Sprintf("amount %d %s at merchant category %s", c.AmountCents, c.Currency, c.MerchantCategory))

	started, err := inv.reviews.MarkInvestigating(ctx, c.WorkspaceID, c.PaymentID)
	if err != nil {
		return fmt.Errorf("mark payment as investigating: %w", err)
	}
	if !started {
		inv.logger.Info("skipping investigation for review that is no longer actionable", slog.String("payment_id", c.PaymentID))
		return nil
	}

	report, err := inv.advisor.Investigate(ctx, c)
	if err != nil {
		return fmt.Errorf("investigate payment: %w", err)
	}

	for _, entry := range report.ToolTranscript {
		inv.step(ctx, c.WorkspaceID, c.PaymentID, "tool_call", entry)
	}

	if err := inv.reviews.Resolve(ctx, c.WorkspaceID, c.PaymentID, report.Summary, report.SummaryPTBR, report.Recommendation); err != nil {
		return fmt.Errorf("resolve review: %w", err)
	}

	inv.step(ctx, c.WorkspaceID, c.PaymentID, "investigation_completed", fmt.Sprintf(
		"recommendation: %s", report.Recommendation))

	for _, n := range inv.notifiers {
		if err := n.Notify(ctx, report); err != nil {
			inv.logger.Error("failed to notify", slog.Any("error", err))
		}
	}

	return nil
}

func (inv *Investigator) step(ctx context.Context, workspaceID, paymentID string, step string, detail string) {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	err := inv.progress.Publish(ctx, domain.ProgressStep{WorkspaceID: workspaceID, TraceParent: carrier.Get("traceparent"), PaymentID: paymentID, Step: step, Detail: detail, At: time.Now().UTC()})
	if err != nil {
		inv.logger.Error("failed to publish progress step", slog.String("paymentID", paymentID), slog.String("step", step), slog.String("detail", detail), slog.Any("error", err))
	}
}
