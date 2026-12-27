package infra

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/jackc/pgx/v5/pgxpool"
)

var reconciliationFindings = metrics.NewGaugeVec(
	"ledger_reconciliation_findings",
	"Current ledger integrity findings discovered by the reconciliation routine.",
	"kind",
)

type ReconciliationReport struct {
	UnbalancedPayments  int64
	InvalidEntryCounts  int64
	MissingReviews      int64
	StaleOutboxRows     int64
	ProcessorMismatches int64
}

func (r ReconciliationReport) clean() bool {
	return r.UnbalancedPayments == 0 && r.InvalidEntryCounts == 0 && r.MissingReviews == 0 && r.ProcessorMismatches == 0
}

// ReconcileOnce checks durable payment, double-entry, local processor, review, and outbox state.
// It is intentionally read-only: repairing money movement requires an operator.
func ReconcileOnce(ctx context.Context, pool *pgxpool.Pool) (ReconciliationReport, error) {
	var report ReconciliationReport
	err := pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE p.status IN ('approved', 'denied') AND COALESCE(e.balance, 0) <> 0),
			COUNT(*) FILTER (WHERE (p.status = 'approved' AND COALESCE(e.entry_count, 0) <> 2) OR (p.status = 'denied' AND COALESCE(e.entry_count, 0) <> 0)),
			(SELECT COUNT(*) FROM payments p2 WHERE p2.status='manual_review' AND NOT EXISTS (
				SELECT 1 FROM reviews rv WHERE rv.payment_id=p2.id)),
			(SELECT COUNT(*) FROM outbox WHERE published_at IS NULL AND created_at < now() - interval '5 minutes'),
			COUNT(*) FILTER (WHERE (p.status = 'approved' AND p.processor_state <> 'succeeded') OR (p.status IN ('denied', 'manual_review') AND p.processor_state <> 'not_charged'))
		FROM payments p
		LEFT JOIN LATERAL (
			SELECT COUNT(*) AS entry_count,
				SUM(CASE direction WHEN 'debit' THEN amount_cents ELSE -amount_cents END) AS balance
			FROM ledger_entries WHERE payment_id=p.id
		) e ON true`,
	).Scan(&report.UnbalancedPayments, &report.InvalidEntryCounts, &report.MissingReviews, &report.StaleOutboxRows, &report.ProcessorMismatches)
	if err != nil {
		return ReconciliationReport{}, fmt.Errorf("query reconciliation invariants: %w", err)
	}
	return report, nil
}

type ReconciliationRunner struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
	every  time.Duration
}

func NewReconciliationRunner(pool *pgxpool.Pool, logger *slog.Logger, every time.Duration) *ReconciliationRunner {
	return &ReconciliationRunner{pool: pool, logger: logger, every: every}
}

func (r *ReconciliationRunner) Run(ctx context.Context) {
	if r.every <= 0 {
		r.every = time.Minute
	}
	r.reconcile(ctx)
	ticker := time.NewTicker(r.every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reconcile(ctx)
		}
	}
}

func (r *ReconciliationRunner) reconcile(ctx context.Context) {
	report, err := ReconcileOnce(ctx, r.pool)
	if err != nil {
		if ctx.Err() == nil {
			r.logger.Error("ledger reconciliation failed", slog.String("error", err.Error()))
		}
		return
	}
	reconciliationFindings.WithLabelValues("unbalanced_payments").Set(float64(report.UnbalancedPayments))
	reconciliationFindings.WithLabelValues("invalid_entry_counts").Set(float64(report.InvalidEntryCounts))
	reconciliationFindings.WithLabelValues("missing_reviews").Set(float64(report.MissingReviews))
	reconciliationFindings.WithLabelValues("stale_outbox_rows").Set(float64(report.StaleOutboxRows))
	reconciliationFindings.WithLabelValues("processor_mismatches").Set(float64(report.ProcessorMismatches))
	if !report.clean() || report.StaleOutboxRows > 0 {
		r.logger.Error("ledger reconciliation found inconsistencies",
			slog.Int64("unbalanced_payments", report.UnbalancedPayments),
			slog.Int64("invalid_entry_counts", report.InvalidEntryCounts),
			slog.Int64("missing_reviews", report.MissingReviews),
			slog.Int64("stale_outbox_rows", report.StaleOutboxRows),
			slog.Int64("processor_mismatches", report.ProcessorMismatches))
	}
}
