package infra

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	kafkago "github.com/segmentio/kafka-go"
)

var outboxUnpublished = metrics.NewGauge(
	"ledger_outbox_unpublished",
	"Outbox rows waiting for publication. Growth means Kafka trouble.")

var outboxOldestUnpublishedAge = metrics.NewGauge(
	"ledger_outbox_oldest_unpublished_seconds",
	"Age in seconds of the oldest unpublished outbox row.")

var reviewQueue = metrics.NewGaugeVec(
	"ledger_reviews",
	"Review cases by current status",
	"status")

type OutboxRelay struct {
	pool    *pgxpool.Pool
	writers map[string]*kafkago.Writer
	logger  *slog.Logger
	every   time.Duration
	batch   int
}

func NewOutboxRelay(pool *pgxpool.Pool, writers map[string]*kafkago.Writer, logger *slog.Logger, every time.Duration, batch int) *OutboxRelay {
	return &OutboxRelay{
		pool:    pool,
		writers: writers,
		logger:  logger,
		every:   every,
		batch:   batch,
	}
}

// Run polls until the context is canceled.
func (r *OutboxRelay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.every)
	defer ticker.Stop()
	gaugeTicker := time.NewTicker(5 * time.Second)
	defer gaugeTicker.Stop()
	retentionTicker := time.NewTicker(24 * time.Hour)
	defer retentionTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := r.drain(ctx); err != nil && ctx.Err() == nil {
				r.logger.Error("failed to drain outbox", "err", err)
			}
		case <-gaugeTicker.C:
			var pending int64
			if err := r.pool.QueryRow(ctx,
				`SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&pending); err == nil {
				outboxUnpublished.WithLabelValues().Set(float64(pending))
			}
			var oldestAge float64
			if err := r.pool.QueryRow(ctx, `
				SELECT COALESCE(EXTRACT(EPOCH FROM (NOW() - MIN(created_at))), 0)
				FROM outbox WHERE published_at IS NULL`).Scan(&oldestAge); err == nil {
				outboxOldestUnpublishedAge.WithLabelValues().Set(oldestAge)
			}
			r.observeReviewQueue(ctx)
		case <-retentionTicker.C:
			if _, err := r.pool.Exec(ctx, `DELETE FROM outbox WHERE id IN (
				SELECT id FROM outbox WHERE published_at < NOW() - INTERVAL '30 days'
				ORDER BY published_at LIMIT 1000
			)`); err != nil && ctx.Err() == nil {
				r.logger.Error("failed to prune published outbox rows", "error", err)
			}
		}
	}
}

func (r *OutboxRelay) observeReviewQueue(ctx context.Context) {
	for _, status := range []string{"pending", "approved", "rejected"} {
		reviewQueue.WithLabelValues(status).Set(0)
	}

	rows, err := r.pool.Query(ctx, "SELECT status, COUNT(*) FROM reviews GROUP BY status")
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return
		}
		reviewQueue.WithLabelValues(status).Set(float64(count))
	}
}

type outboxRow struct {
	id      int64
	topic   string
	key     string
	payload []byte
}

func (r *OutboxRelay) drain(ctx context.Context) error {
	for i := 0; i < r.batch; i++ {
		row, found, err := r.claimNext(ctx)
		if err != nil {
			return err
		}
		if !found {
			return nil
		}

		writer, ok := r.writers[row.topic]
		if !ok {
			claimErr := r.releaseClaim(ctx, row.id)
			return errors.Join(fmt.Errorf("no writer for outbox topic %q", row.topic), claimErr)
		}

		msg := kafkago.Message{Key: []byte(row.key), Value: row.payload}
		if err := writer.WriteMessages(ctx, msg); err != nil {
			claimErr := r.releaseClaim(ctx, row.id)
			return errors.Join(fmt.Errorf("failed to publish outbox row %d: %w", row.id, err), claimErr)
		}

		tag, err := r.pool.Exec(ctx,
			`UPDATE outbox SET published_at = NOW(), claim_until = NULL
			 WHERE id = $1 AND published_at IS NULL`, row.id)
		if err != nil {
			return fmt.Errorf("mark outbox row %d published: %w", row.id, err)
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("mark outbox row %d published: claim expired or row was already published", row.id)
		}
	}
	return nil
}

func (r *OutboxRelay) claimNext(ctx context.Context) (outboxRow, bool, error) {
	var row outboxRow
	err := r.pool.QueryRow(ctx,
		`WITH candidate AS (
			SELECT id FROM outbox
			WHERE published_at IS NULL
			  AND (claim_until IS NULL OR claim_until < NOW())
			ORDER BY id
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE outbox AS pending
		SET claim_until = NOW() + INTERVAL '1 minute'
		FROM candidate
		WHERE pending.id = candidate.id
		RETURNING pending.id, pending.topic, pending.key, pending.payload`,
	).Scan(&row.id, &row.topic, &row.key, &row.payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return outboxRow{}, false, nil
	}
	if err != nil {
		return outboxRow{}, false, fmt.Errorf("claim outbox row: %w", err)
	}
	return row, true, nil
}

func (r *OutboxRelay) releaseClaim(ctx context.Context, id int64) error {
	if _, err := r.pool.Exec(ctx,
		`UPDATE outbox SET claim_until = NULL
		 WHERE id = $1 AND published_at IS NULL`, id); err != nil {
		return fmt.Errorf("release outbox row %d claim: %w", id, err)
	}
	return nil
}
