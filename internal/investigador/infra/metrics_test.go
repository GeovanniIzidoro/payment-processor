package infra

import (
	"context"
	"errors"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

type timedAdvisorStub struct {
	report domain.Report
	err    error
	calls  int
	got    domain.PaymentCase
}

func (s *timedAdvisorStub) Investigate(_ context.Context, c domain.PaymentCase) (domain.Report, error) {
	s.calls++
	s.got = c
	return s.report, s.err
}

func TestTimedAdvisorDelegatesReportAndError(t *testing.T) {
	c := domain.PaymentCase{PaymentID: "metrics-1"}
	report := domain.Report{PaymentID: c.PaymentID, Recommendation: domain.RecommendApprove}
	inner := &timedAdvisorStub{report: report}
	got, err := NewTimedAdvisor("gemini", inner).Investigate(context.Background(), c)
	if err != nil || got.PaymentID != report.PaymentID || inner.calls != 1 || inner.got.PaymentID != c.PaymentID {
		t.Fatalf("report=%#v err=%v inner=%#v", got, err, inner)
	}
	wantErr := errors.New("model failed")
	inner.err = wantErr
	got, err = NewTimedAdvisor("rules", inner).Investigate(context.Background(), c)
	if !errors.Is(err, wantErr) || got.PaymentID != report.PaymentID || inner.calls != 2 {
		t.Fatalf("error result=%#v err=%v calls=%d", got, err, inner.calls)
	}
}

func TestMetricsNotifierAcceptsRecommendations(t *testing.T) {
	for _, recommendation := range []string{domain.RecommendApprove, domain.RecommendDeny, domain.RecommendEscalate} {
		if err := NewMetricsNotifier().Notify(context.Background(), domain.Report{Recommendation: recommendation}); err != nil {
			t.Errorf("Notify(%q) error = %v", recommendation, err)
		}
	}
}
