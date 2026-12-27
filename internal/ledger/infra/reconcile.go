package infra

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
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
	StripeMismatches    int64
	StripeCheckErrors   int64
	StripeUnresolved    int64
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
	stripe StripeRetriever
}

type StripeRetriever interface {
	Retrieve(ctx context.Context, reference string) (usecase.ProcessorResult, error)
}

type StripeReferenceFinder interface {
	FindPaymentIntentByPaymentID(ctx context.Context, paymentID string) (usecase.ProcessorResult, bool, error)
}

func NewReconciliationRunner(pool *pgxpool.Pool, logger *slog.Logger, every time.Duration, stripe ...StripeRetriever) *ReconciliationRunner {
	runner := &ReconciliationRunner{pool: pool, logger: logger, every: every}
	if len(stripe) > 0 {
		runner.stripe = stripe[0]
	}
	return runner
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
	if r.stripe != nil {
		stripeReport, err := ReconcileStripeOnce(ctx, r.pool, r.stripe, 100)
		if err != nil {
			r.logger.Error("Stripe reconciliation failed", slog.String("error", err.Error()))
		} else {
			reconciliationFindings.WithLabelValues("stripe_mismatches").Set(float64(stripeReport.StripeMismatches))
			reconciliationFindings.WithLabelValues("stripe_check_errors").Set(float64(stripeReport.StripeCheckErrors))
			reconciliationFindings.WithLabelValues("stripe_unresolved").Set(float64(stripeReport.StripeUnresolved))
			if stripeReport.StripeMismatches > 0 || stripeReport.StripeCheckErrors > 0 || stripeReport.StripeUnresolved > 0 {
				r.logger.Error("Stripe reconciliation findings", slog.Int64("mismatches", stripeReport.StripeMismatches), slog.Int64("check_errors", stripeReport.StripeCheckErrors), slog.Int64("unresolved", stripeReport.StripeUnresolved))
			}
		}
	}
	if !report.clean() || report.StaleOutboxRows > 0 {
		r.logger.Error("ledger reconciliation found inconsistencies",
			slog.Int64("unbalanced_payments", report.UnbalancedPayments),
			slog.Int64("invalid_entry_counts", report.InvalidEntryCounts),
			slog.Int64("missing_reviews", report.MissingReviews),
			slog.Int64("stale_outbox_rows", report.StaleOutboxRows),
			slog.Int64("processor_mismatches", report.ProcessorMismatches))
	}
}

// ReconcileStripeOnce retrieves persisted Stripe PaymentIntents in bounded batches.
// It records the remote status and reports differences without changing ledger decisions.
func ReconcileStripeOnce(ctx context.Context, pool *pgxpool.Pool, stripe StripeRetriever, limit int) (ReconciliationReport, error) {
	var report ReconciliationReport
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := pool.Query(ctx, `
		SELECT id::text, COALESCE(processor_reference, ''), COALESCE(processor_status, '')
		FROM payments
		WHERE status = 'approved'
		  AND (processor_reference IS NULL OR processor_reference NOT LIKE 'fake_%')
		  AND (processor_reconciled_at IS NULL OR processor_reconciled_at < now() - interval '5 minutes')
		ORDER BY processor_reconciled_at NULLS FIRST, created_at
		LIMIT $1`, limit)
	if err != nil {
		return report, fmt.Errorf("select Stripe intents for reconciliation: %w", err)
	}
	type intentRow struct{ paymentID, reference, localStatus string }
	items := make([]intentRow, 0, limit)
	for rows.Next() {
		var item intentRow
		if err := rows.Scan(&item.paymentID, &item.reference, &item.localStatus); err != nil {
			rows.Close()
			return report, fmt.Errorf("scan Stripe reconciliation row: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return report, fmt.Errorf("read Stripe reconciliation rows: %w", err)
	}
	rows.Close()
	for _, item := range items {
		if item.localStatus == "" {
			item.localStatus = "succeeded"
		}
		if item.reference == "" {
			finder, ok := stripe.(StripeReferenceFinder)
			if !ok {
				report.StripeUnresolved++
				continue
			}
			found, exists, err := finder.FindPaymentIntentByPaymentID(ctx, item.paymentID)
			if err != nil {
				if _, updateErr := pool.Exec(ctx, `UPDATE payments SET processor_reconciled_at=now() WHERE id=$1`, item.paymentID); updateErr != nil {
					return report, fmt.Errorf("defer Stripe lookup retry for %s: %w", item.paymentID, updateErr)
				}
				report.StripeCheckErrors++
				continue
			}
			if !exists {
				if _, err := pool.Exec(ctx, `UPDATE payments SET processor_reconciled_at=now() WHERE id=$1`, item.paymentID); err != nil {
					return report, fmt.Errorf("defer Stripe search retry for %s: %w", item.paymentID, err)
				}
				report.StripeUnresolved++
				continue
			}
			item.reference = found.Reference
			if _, err := pool.Exec(ctx, `UPDATE payments SET processor_reference=$2 WHERE id=$1 AND processor_reference IS NULL`, item.paymentID, item.reference); err != nil {
				return report, fmt.Errorf("persist recovered Stripe reference for %s: %w", item.paymentID, err)
			}
		}
		remote, err := stripe.Retrieve(ctx, item.reference)
		if err != nil {
			if _, updateErr := pool.Exec(ctx, `UPDATE payments SET processor_reconciled_at=now() WHERE id=$1`, item.paymentID); updateErr != nil {
				return report, fmt.Errorf("defer Stripe retrieve retry for %s: %w", item.paymentID, updateErr)
			}
			report.StripeCheckErrors++
			continue
		}
		if remote.Status != item.localStatus {
			report.StripeMismatches++
		}
		if _, err := pool.Exec(ctx, `UPDATE payments SET processor_remote_status=$2, processor_reconciled_at=now() WHERE id=$1`, item.paymentID, remote.Status); err != nil {
			return report, fmt.Errorf("persist Stripe reconciliation result for %s: %w", item.paymentID, err)
		}
	}
	return report, nil
}
