package infra

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/jackc/pgx/v5/pgconn"
	kafkago "github.com/segmentio/kafka-go"
)

type reviewDBStub struct {
	query string
	args  []any
	err   error
	calls int
}

func (s *reviewDBStub) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	s.calls++
	s.query = query
	s.args = args
	return pgconn.NewCommandTag("UPDATE 1"), s.err
}

func TestReviewRepositoryMarkInvestigating(t *testing.T) {
	db := &reviewDBStub{}
	started, err := NewReviewRepository(db).MarkInvestigating(context.Background(), "workspace-1", "pay-1")
	if err != nil {
		t.Fatalf("MarkInvestigating() error = %v", err)
	}
	if !started || db.calls != 1 || !strings.Contains(db.query, "status = 'investigating'") || !strings.Contains(db.query, "status IN ('pending', 'investigating')") || !strings.Contains(db.query, "p.workspace_id = $1") || len(db.args) != 2 || db.args[0] != "workspace-1" || db.args[1] != "pay-1" {
		t.Fatalf("unexpected update: query=%q args=%#v calls=%d", db.query, db.args, db.calls)
	}
}

func TestReviewRepositoryResolveOnlyUpdatesNonClosedReview(t *testing.T) {
	db := &reviewDBStub{}
	if err := NewReviewRepository(db).Resolve(context.Background(), "workspace-1", "pay-2", "report", "relatório", "deny"); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !strings.Contains(db.query, "status <> 'closed'") || !strings.Contains(db.query, "p.workspace_id = $1") || len(db.args) != 5 || db.args[0] != "workspace-1" || db.args[1] != "pay-2" || db.args[2] != "report" || db.args[3] != "relatório" || db.args[4] != "deny" {
		t.Fatalf("unexpected resolve update: query=%q args=%#v", db.query, db.args)
	}
}

func TestReviewRepositoryWrapsDatabaseErrors(t *testing.T) {
	wantErr := errors.New("postgres down")
	db := &reviewDBStub{err: wantErr}
	_, err := NewReviewRepository(db).MarkInvestigating(context.Background(), "workspace-1", "pay-3")
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "mark investigating") {
		t.Fatalf("MarkInvestigating() error = %v, want wrapped DB error", err)
	}
	err = NewReviewRepository(db).Resolve(context.Background(), "workspace-1", "pay-3", "report", "relatório", "approve")
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "resolve review") {
		t.Fatalf("Resolve() error = %v, want wrapped DB error", err)
	}
}

type progressWriterStub struct {
	messages []kafkago.Message
	err      error
	ctxErr   error
}

func (s *progressWriterStub) WriteMessages(ctx context.Context, messages ...kafkago.Message) error {
	s.messages = append(s.messages, messages...)
	s.ctxErr = ctx.Err()
	return s.err
}

func TestKafkaProgressPublisherEncodesProgressAndKeysByPayment(t *testing.T) {
	writer := &progressWriterStub{}
	step := domain.ProgressStep{PaymentID: "pay-4", Step: "tool_call", Detail: "geo lookup", At: time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC)}
	if err := NewKafkaProgressPublisher(writer).Publish(context.Background(), step); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	if len(writer.messages) != 1 || string(writer.messages[0].Key) != step.PaymentID {
		t.Fatalf("published messages = %#v", writer.messages)
	}
	var got domain.ProgressStep
	if err := json.Unmarshal(writer.messages[0].Value, &got); err != nil {
		t.Fatalf("unmarshal published value: %v", err)
	}
	if got != step {
		t.Fatalf("published step = %#v, want %#v", got, step)
	}
}

func TestKafkaProgressPublisherPropagatesWriteErrorAndContext(t *testing.T) {
	wantErr := errors.New("kafka down")
	writer := &progressWriterStub{err: wantErr}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := NewKafkaProgressPublisher(writer).Publish(ctx, domain.ProgressStep{PaymentID: "pay-5"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Publish() error = %v, want kafka error", err)
	}
	if writer.ctxErr != context.Canceled {
		t.Fatalf("writer context error = %v, want canceled", writer.ctxErr)
	}
}

func TestKafkaProgressPublisherReturnsMarshalError(t *testing.T) {
	wantErr := errors.New("encode failed")
	writer := &progressWriterStub{}
	publisher := &KafkaProgressPublisher{writer: writer, marshal: func(any) ([]byte, error) { return nil, wantErr }}
	err := publisher.Publish(context.Background(), domain.ProgressStep{PaymentID: "pay-6"})
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "marshal step") {
		t.Fatalf("Publish() error = %v, want wrapped marshal error", err)
	}
	if len(writer.messages) != 0 {
		t.Fatalf("writer called after marshal error: %#v", writer.messages)
	}
}
