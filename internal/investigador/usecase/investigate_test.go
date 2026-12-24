package usecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

type advisorStub struct {
	report domain.Report
	err    error
	calls  int
	got    domain.PaymentCase
}

func (s *advisorStub) Investigate(_ context.Context, c domain.PaymentCase) (domain.Report, error) {
	s.calls++
	s.got = c
	return s.report, s.err
}

type reviewStub struct {
	markErr, resolveErr                    error
	marks, resolves                        int
	notStarted                             bool
	markedID, resolvedID                   string
	markedWorkspaceID, resolvedWorkspaceID string
	report, recommendation                 string
}

func (s *reviewStub) MarkInvestigating(_ context.Context, workspaceID, id string) (bool, error) {
	s.marks++
	s.markedWorkspaceID, s.markedID = workspaceID, id
	return !s.notStarted, s.markErr
}

func (s *reviewStub) Resolve(_ context.Context, workspaceID, id, report, reportPTBR, recommendation string) error {
	s.resolves++
	s.resolvedWorkspaceID = workspaceID
	s.resolvedID, s.report, s.recommendation = id, report, recommendation
	return s.resolveErr
}

type progressStub struct {
	steps []domain.ProgressStep
	err   error
}

func (s *progressStub) Publish(_ context.Context, step domain.ProgressStep) error {
	s.steps = append(s.steps, step)
	return s.err
}

type notifierStub struct {
	err   error
	calls int
	got   domain.Report
}

func (s *notifierStub) Notify(_ context.Context, report domain.Report) error {
	s.calls++
	s.got = report
	return s.err
}

func newInvestigatorForTest(a Advisor, r ReviewRepository, p ProgressPublisher, ns ...Notifier) *Investigator {
	return NewInvestigator(a, r, p, ns, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestHandleSkipsNonReviewPayment(t *testing.T) {
	a, r, p := &advisorStub{}, &reviewStub{}, &progressStub{}
	err := newInvestigatorForTest(a, r, p).Handle(context.Background(), domain.PaymentCase{Status: "approved"})
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if a.calls != 0 || r.marks != 0 || len(p.steps) != 0 {
		t.Fatalf("unexpected work for non-review payment: advisor=%d marks=%d steps=%d", a.calls, r.marks, len(p.steps))
	}
}

func TestHandleRunsInvestigationAndPublishesToolTranscript(t *testing.T) {
	c := domain.PaymentCase{WorkspaceID: "workspace-1", PaymentID: "pay-1", Status: "manual_review", AmountCents: 1200, Currency: "BRL", MerchantCategory: "crypto"}
	report := domain.Report{PaymentID: "pay-1", Summary: "signals found", Recommendation: domain.RecommendEscalate, ToolTranscript: []string{"geo_lookup(ip)", "geo_lookup -> BR"}}
	a, r, p := &advisorStub{report: report}, &reviewStub{}, &progressStub{}
	n := &notifierStub{}
	if err := newInvestigatorForTest(a, r, p, n).Handle(context.Background(), c); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if a.calls != 1 || !reflect.DeepEqual(a.got, c) {
		t.Fatalf("advisor got calls=%d case=%#v", a.calls, a.got)
	}
	if r.marks != 1 || r.markedWorkspaceID != c.WorkspaceID || r.markedID != c.PaymentID || r.resolves != 1 || r.resolvedWorkspaceID != c.WorkspaceID || r.resolvedID != c.PaymentID || r.report != report.Summary || r.recommendation != report.Recommendation {
		t.Fatalf("review calls not as expected: %#v", r)
	}
	if n.calls != 1 || !reflect.DeepEqual(n.got, report) {
		t.Fatalf("notifier got calls=%d report=%#v", n.calls, n.got)
	}
	want := []string{"investigation_started", "tool_call", "tool_call", "investigation_completed"}
	if len(p.steps) != len(want) {
		t.Fatalf("published %d steps, want %d: %#v", len(p.steps), len(want), p.steps)
	}
	for i, step := range p.steps {
		if step.PaymentID != c.PaymentID || step.Step != want[i] {
			t.Errorf("step[%d] = %#v, want payment %q step %q", i, step, c.PaymentID, want[i])
		}
	}
	if p.steps[1].Detail != report.ToolTranscript[0] || p.steps[2].Detail != report.ToolTranscript[1] {
		t.Fatalf("tool call details missing: %#v", p.steps)
	}
}

func TestHandleStopsWhenMarkingReviewFails(t *testing.T) {
	wantErr := errors.New("database unavailable")
	a, r, p := &advisorStub{}, &reviewStub{markErr: wantErr}, &progressStub{}
	err := newInvestigatorForTest(a, r, p).Handle(context.Background(), domain.PaymentCase{PaymentID: "pay-2", Status: "manual_review"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Handle() error = %v, want wrapped %v", err, wantErr)
	}
	if a.calls != 0 || r.resolves != 0 {
		t.Fatalf("continued after MarkInvestigating failure: advisor=%d resolve=%d", a.calls, r.resolves)
	}
}

func TestHandleSkipsReviewAlreadyResolvedOrClosed(t *testing.T) {
	a, r := &advisorStub{}, &reviewStub{notStarted: true}
	if err := newInvestigatorForTest(a, r, &progressStub{}).Handle(context.Background(), domain.PaymentCase{PaymentID: "pay-done", Status: "manual_review"}); err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if a.calls != 0 || r.resolves != 0 {
		t.Fatalf("reprocessed terminal review: advisor=%d resolves=%d", a.calls, r.resolves)
	}
}

func TestHandleReturnsAdvisorFailureWithoutResolving(t *testing.T) {
	wantErr := errors.New("model unavailable")
	a, r := &advisorStub{err: wantErr}, &reviewStub{}
	err := newInvestigatorForTest(a, r, &progressStub{}).Handle(context.Background(), domain.PaymentCase{PaymentID: "pay-3", Status: "manual_review"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Handle() error = %v, want wrapped %v", err, wantErr)
	}
	if r.resolves != 0 {
		t.Fatalf("Resolve called %d times after advisor failure", r.resolves)
	}
}

func TestHandleReturnsResolveFailureWithoutNotifying(t *testing.T) {
	wantErr := errors.New("write failed")
	a, r, n := &advisorStub{report: domain.Report{Recommendation: domain.RecommendDeny}}, &reviewStub{resolveErr: wantErr}, &notifierStub{}
	err := newInvestigatorForTest(a, r, &progressStub{}, n).Handle(context.Background(), domain.PaymentCase{PaymentID: "pay-4", Status: "manual_review"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Handle() error = %v, want wrapped %v", err, wantErr)
	}
	if n.calls != 0 {
		t.Fatalf("notifier called %d times after Resolve failure", n.calls)
	}
}

func TestHandleTreatsProgressAndNotifierFailuresAsBestEffort(t *testing.T) {
	a := &advisorStub{report: domain.Report{PaymentID: "pay-5", Recommendation: domain.RecommendApprove}}
	r, p, n := &reviewStub{}, &progressStub{err: errors.New("kafka unavailable")}, &notifierStub{err: errors.New("webhook unavailable")}
	if err := newInvestigatorForTest(a, r, p, n).Handle(context.Background(), domain.PaymentCase{PaymentID: "pay-5", Status: "manual_review"}); err != nil {
		t.Fatalf("Handle() error = %v, want best-effort side effects", err)
	}
	if r.resolves != 1 || n.calls != 1 {
		t.Fatalf("core flow did not complete: resolves=%d notifications=%d", r.resolves, n.calls)
	}
}
