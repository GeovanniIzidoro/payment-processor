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
}

func (r *readerStub) ReadMessage(context.Context) (kafkago.Message, error) {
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

type consumerAdvisorStub struct {
	calls int
	got   domain.PaymentCase
	err   error
}

func (a *consumerAdvisorStub) Investigate(_ context.Context, c domain.PaymentCase) (domain.Report, error) {
	a.calls++
	a.got = c
	return domain.Report{PaymentID: c.PaymentID}, a.err
}

type consumerReviewsStub struct{ marks, resolves int }

func (r *consumerReviewsStub) MarkInvestigating(context.Context, string, string) error {
	r.marks++
	return nil
}
func (r *consumerReviewsStub) Resolve(context.Context, string, string, string, string) error {
	r.resolves++
	return nil
}

type consumerProgressStub struct{}

func (consumerProgressStub) Publish(context.Context, domain.ProgressStep) error { return nil }

func TestConsumerRunDecodesManualReviewAndHandlesIt(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{Topic: "payments", Partition: 1, Offset: 9, Key: []byte("pay-1"), Value: []byte(`{"workspace_id":"workspace-1","payment_id":"pay-1","account_id":"acct-1","amount_cents":900,"currency":"BRL","status":"manual_review","merchant_category":"crypto"}`)}}}
	a, reviews := &consumerAdvisorStub{}, &consumerReviewsStub{}
	inv := usecase.NewInvestigator(a, reviews, consumerProgressStub{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := NewConsumer(reader, inv, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "read message") {
		t.Fatalf("Run() error = %v, want exhausted reader error", err)
	}
	if a.calls != 1 || a.got.WorkspaceID != "workspace-1" || a.got.PaymentID != "pay-1" || a.got.AccountID != "acct-1" || a.got.AmountCents != 900 || a.got.Status != "manual_review" {
		t.Fatalf("decoded event = %#v, advisor calls=%d", a.got, a.calls)
	}
	if reviews.marks != 1 || reviews.resolves != 1 {
		t.Fatalf("review calls: marks=%d resolves=%d", reviews.marks, reviews.resolves)
	}
}

func TestConsumerRunReturnsReadError(t *testing.T) {
	wantErr := errors.New("kafka unavailable")
	err := NewConsumer(&readerStub{errs: []error{wantErr}}, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "read message") {
		t.Fatalf("Run() error = %v, want wrapped read error", err)
	}
}

func TestConsumerRunReturnsInvalidJSON(t *testing.T) {
	err := NewConsumer(&readerStub{messages: []kafkago.Message{{Value: []byte("not-json")}}}, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unmarshal message") {
		t.Fatalf("Run() error = %v, want unmarshal error", err)
	}
}

func TestConsumerRunContinuesAfterInvestigationError(t *testing.T) {
	reader := &readerStub{messages: []kafkago.Message{{Value: []byte(`{"payment_id":"pay-error","status":"manual_review"}`)}}}
	a := &consumerAdvisorStub{err: errors.New("model unavailable")}
	reviews := &consumerReviewsStub{}
	inv := usecase.NewInvestigator(a, reviews, consumerProgressStub{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := NewConsumer(reader, inv, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "reader exhausted") {
		t.Fatalf("Run() error = %v, want next read error after handled investigation failure", err)
	}
	if a.calls != 1 || reviews.resolves != 0 {
		t.Fatalf("advisor calls=%d review resolves=%d", a.calls, reviews.resolves)
	}
}
