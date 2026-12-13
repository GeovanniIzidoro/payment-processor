package infra

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/jackc/pgx/v5/pgconn"
	kafkago "github.com/segmentio/kafka-go"
)

// ReviewRepository updates review rows in Postgres.
type ReviewRepository struct {
	pool reviewDB
}

type reviewDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// NewReviewRepository wires the pool.
func NewReviewRepository(pool reviewDB) *ReviewRepository {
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
	writer  progressWriter
	marshal func(any) ([]byte, error)
}

type progressWriter interface {
	WriteMessages(context.Context, ...kafkago.Message) error
}

// NewKafkaProgressPublisher wires the writer.
func NewKafkaProgressPublisher(writer progressWriter) *KafkaProgressPublisher {
	return &KafkaProgressPublisher{writer: writer, marshal: json.Marshal}
}

// Publish sends one step keyed by payment id.
func (p *KafkaProgressPublisher) Publish(ctx context.Context, step domain.ProgressStep) error {
	payload, err := p.marshal(step)
	if err != nil {
		return fmt.Errorf("marshal step: %w", err)
	}
	return p.writer.WriteMessages(ctx, kafkago.Message{
		Key:   []byte(step.PaymentID),
		Value: payload,
	})
}
