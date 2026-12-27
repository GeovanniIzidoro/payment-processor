package infra

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/huncoding/payment-processor-course/internal/investigador/usecase"
	kafkago "github.com/segmentio/kafka-go"
)

type readerStub struct {
	messages []kafkago.Message
	errs     []error
	calls    int
	commits  []kafkago.Message
}

func (r *readerStub) FetchMessage(context.Context) (kafkago.Message, error) {
	i := r.calls
	r.calls++
	if i < len(r.errs) && r.errs[i] != nil {
		return kafkago.Message{}, r.errs[i]
	}
	if i < len(r.messages) {
		return r.messages[i], nil
	}
	return kafkago.Message{}, errors.New("reader exhausted")
}

func (r *readerStub) CommitMessages(_ context.Context, messages ...kafkago.Message) error {
	r.commits = append(r.commits, messages...)
	return nil
}

type deadLetterWriterStub struct {
	messages []kafkago.Message
	err      error
}

func (w *deadLetterWriterStub) WriteMessages(_ context.Context, messages ...kafkago.Message) error {
	if w.err != nil {
		return w.err
	}
	w.messages = append(w.messages, messages...)
	return nil
}

type consumerAdvisorStub struct {
	calls int
	got   domain.PaymentCase
	err   error
	errs  []error
}

func (a *consumerAdvisorStub) Investigate(_ context.Context, c domain.PaymentCase) (domain.Report, error) {
	a.calls++
	a.got = c
	if a.calls <= len(a.errs) {
		return domain.Report{PaymentID: c.PaymentID}, a.errs[a.calls-1]
	}
	return domain.Report{PaymentID: c.PaymentID}, a.err
}

type consumerReviewsStub struct{ marks, resolves int }

func (r *consumerReviewsStub) MarkInvestigating(context.Context, string, string) (bool, error) {
	r.marks++
	return true, nil
}
func (r *consumerReviewsStub) Resolve(context.Context, string, string, string, string, string) error {
	r.resolves++
	return nil
}

type consumerProgressStub struct{}

func (consumerProgressStub) Publish(context.Context, domain.ProgressStep) error { return nil }

func TestConsumerRunDecodesManualReviewAndHandlesIt(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{Topic: "payments", Partition: 1, Offset: 9, Key: []byte("pay-1"), Value: []byte(`{"workspace_id":"workspace-1","payment_id":"pay-1","account_id":"acct-1","amount_cents":900,"currency":"BRL","status":"manual_review","merchant_category":"crypto"}`)}}}
	a, reviews := &consumerAdvisorStub{}, &consumerReviewsStub{}
	inv := usecase.NewInvestigator(a, reviews, consumerProgressStub{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := NewConsumer(reader, nil, inv, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fetch message") {
		t.Fatalf("Run() error = %v, want exhausted reader error", err)
	}
	if a.calls != 1 || a.got.WorkspaceID != "workspace-1" || a.got.PaymentID != "pay-1" || a.got.AccountID != "acct-1" || a.got.AmountCents != 900 || a.got.Status != "manual_review" {
		t.Fatalf("decoded event = %#v, advisor calls=%d", a.got, a.calls)
	}
	if reviews.marks != 1 || reviews.resolves != 1 {
		t.Fatalf("review calls: marks=%d resolves=%d", reviews.marks, reviews.resolves)
	}
	if len(reader.commits) != 1 || reader.commits[0].Offset != 9 {
		t.Fatalf("committed messages = %#v, want offset 9 after successful investigation", reader.commits)
	}
}

func TestConsumerRunReturnsReadError(t *testing.T) {
	wantErr := errors.New("kafka unavailable")
	err := NewConsumer(&readerStub{errs: []error{wantErr}}, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "fetch message") {
		t.Fatalf("Run() error = %v, want wrapped read error", err)
	}
}

func TestConsumerRunReturnsInvalidJSON(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{Topic: "payments.events", Partition: 1, Offset: 4, Value: []byte("not-json")}}}
	err := NewConsumer(reader, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unmarshal message") {
		t.Fatalf("Run() error = %v, want unmarshal error", err)
	}
	if len(reader.commits) != 0 {
		t.Fatalf("malformed message was committed without dead-letter delivery: %#v", reader.commits)
	}
}

func TestConsumerRunDeadLettersMalformedMessageBeforeCommit(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{Topic: "payments.events", Partition: 1, Offset: 4, Key: []byte("pay-bad"), Value: []byte("not-json")}}}
	deadLetters := &deadLetterWriterStub{}
	err := NewConsumer(reader, deadLetters, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fetch message") {
		t.Fatalf("Run() error = %v, want exhausted reader error after DLQ", err)
	}
	if len(deadLetters.messages) != 1 || string(deadLetters.messages[0].Key) != "pay-bad" || string(deadLetters.messages[0].Value) != "not-json" {
		t.Fatalf("dead-letter messages = %#v", deadLetters.messages)
	}
	if len(reader.commits) != 1 || reader.commits[0].Offset != 4 {
		t.Fatalf("committed messages = %#v, want offset 4 after DLQ publish", reader.commits)
	}
}

func TestConsumerRunRetriesThenDeadLettersFailedInvestigation(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{Value: []byte(`{"payment_id":"pay-error","status":"manual_review"}`)}}}
	a := &consumerAdvisorStub{err: errors.New("model unavailable")}
	reviews := &consumerReviewsStub{}
	inv := usecase.NewInvestigator(a, reviews, consumerProgressStub{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	deadLetters := &deadLetterWriterStub{}
	err := NewConsumer(reader, deadLetters, inv, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fetch message") {
		t.Fatalf("Run() error = %v, want exhausted reader error after DLQ", err)
	}
	if a.calls != maxInvestigationAttempts || reviews.resolves != 0 {
		t.Fatalf("advisor calls=%d review resolves=%d", a.calls, reviews.resolves)
	}
	if len(deadLetters.messages) != 1 || len(reader.commits) != 1 {
		t.Fatalf("deadletters=%d commits=%d", len(deadLetters.messages), len(reader.commits))
	}
}

func TestConsumerRunCommitsAfterTransientInvestigationRecovery(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{
		Topic: "payments.events", Partition: 1, Offset: 12, Key: []byte("pay-retry"),
		Value: []byte(`{"workspace_id":"workspace-1","payment_id":"pay-retry","status":"manual_review"}`),
	}}}
	a := &consumerAdvisorStub{errs: []error{errors.New("model temporarily unavailable")}}
	reviews := &consumerReviewsStub{}
	inv := usecase.NewInvestigator(a, reviews, consumerProgressStub{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	deadLetters := &deadLetterWriterStub{}
	err := NewConsumer(reader, deadLetters, inv, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fetch message") {
		t.Fatalf("Run() error = %v, want exhausted reader error after successful retry", err)
	}
	if a.calls != 2 || reviews.resolves != 1 {
		t.Fatalf("advisor calls=%d review resolves=%d, want retry then resolve once", a.calls, reviews.resolves)
	}
	if len(deadLetters.messages) != 0 || len(reader.commits) != 1 || reader.commits[0].Offset != 12 {
		t.Fatalf("deadletters=%d commits=%#v, want successful message committed without DLQ", len(deadLetters.messages), reader.commits)
	}
}
