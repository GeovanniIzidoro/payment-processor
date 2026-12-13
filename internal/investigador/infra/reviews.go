package infra

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/jackc/pgx/v5/pgxpool"
	kafkago "github.com/segmentio/kafka-go"
)

// ReviewRepository updates review rows in Postgres.
type ReviewRepository struct {
	pool *pgxpool.Pool
}

// NewReviewRepository wires the pool.
func NewReviewRepository(pool *pgxpool.Pool) *ReviewRepository {
	return &ReviewRepository{pool: pool}
}

// MarkInvestigating flips the review to investigating.
func (r *ReviewRepository) MarkInvestigating(ctx context.Context, paymentID string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE reviews SET status = 'investigating', updated_at = now()
		 WHERE payment_id = $1 AND status = 'pending'`, paymentID)
	if err != nil {
		return fmt.Errorf("mark investigating: %w", err)
	}
	return nil
}

// Resolve stores the final report and the recommendation. Closed
// reviews are never touched: a human decision outranks a late agent.
func (r *ReviewRepository) Resolve(ctx context.Context, paymentID, report, recommendation string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE reviews SET status = 'resolved', report = $2,
		        recommendation = $3, updated_at = now()
		 WHERE payment_id = $1 AND status <> 'closed'`, paymentID, report, recommendation)
	if err != nil {
		return fmt.Errorf("resolve review: %w", err)
	}
	return nil
}

// KafkaProgressPublisher emits progress steps to the review events
// topic consumed by the gateway SSE endpoint.
type KafkaProgressPublisher struct {
	writer *kafkago.Writer
}

// NewKafkaProgressPublisher wires the writer.
func NewKafkaProgressPublisher(writer *kafkago.Writer) *KafkaProgressPublisher {
	return &KafkaProgressPublisher{writer: writer}
}

// Publish sends one step keyed by payment id.
func (p *KafkaProgressPublisher) Publish(ctx context.Context, step domain.ProgressStep) error {
	payload, err := json.Marshal(step)
	if err != nil {
		return fmt.Errorf("marshal step: %w", err)
	}
	return p.writer.WriteMessages(ctx, kafkago.Message{
		Key:   []byte(step.PaymentID),
		Value: payload,
	})
}
