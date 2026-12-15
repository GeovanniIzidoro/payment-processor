package adapter

import (
	"testing"

	dto "github.com/prometheus/client_model/go"
)

func counterValue(t *testing.T, fn func(*dto.Metric) error) float64 {
	t.Helper()
	var m dto.Metric
	if err := fn(&m); err != nil {
		t.Fatalf("read metric: %v", err)
	}
	return m.GetCounter().GetValue()
}

func TestCountDecision(t *testing.T) {
	beforeCount := counterValue(t, decisions.WithLabelValues("approved", "false").Write)
	beforeVolume := counterValue(t, amountVolume.WithLabelValues("approved").Write)

	countDecision("approved", false, 2500)
	if got := counterValue(t, decisions.WithLabelValues("approved", "false").Write); got != beforeCount+1 {
		t.Fatalf("decisions counter = %v, want %v", got, beforeCount+1)
	}
	if got := counterValue(t, amountVolume.WithLabelValues("approved").Write); got != beforeVolume+2500 {
		t.Fatalf("amountVolume counter = %v, want %v", got, beforeVolume+2500)
	}

	beforeReplay := counterValue(t, decisions.WithLabelValues("approved", "true").Write)
	countDecision("approved", true, 2500)
	if got := counterValue(t, decisions.WithLabelValues("approved", "true").Write); got != beforeReplay+1 {
		t.Fatalf("replayed decisions counter = %v, want %v", got, beforeReplay+1)
	}
	if got := counterValue(t, amountVolume.WithLabelValues("approved").Write); got != beforeVolume+2500 {
		t.Fatalf("replayed decision changed amountVolume to %v, want %v", got, beforeVolume+2500)
	}
}

func TestCountReviewDecision(t *testing.T) {
	tests := []struct {
		name     string
		decision string
		followed bool
		wantLbl  string
	}{
		{name: "followed recommendation", decision: "approved", followed: true, wantLbl: "true"},
		{name: "overrode recommendation", decision: "denied", followed: false, wantLbl: "false"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := counterValue(t, reviewDecisions.WithLabelValues(tt.decision, tt.wantLbl).Write)
			countReviewDecision(tt.decision, tt.followed)
			if got := counterValue(t, reviewDecisions.WithLabelValues(tt.decision, tt.wantLbl).Write); got != before+1 {
				t.Fatalf("reviewDecisions counter = %v, want %v", got, before+1)
			}
		})
	}
}
