package adapter

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func histogramCount(t *testing.T, observer prometheus.Observer) uint64 {
	t.Helper()
	metric, ok := observer.(prometheus.Metric)
	if !ok {
		t.Fatal("histogram observer does not implement prometheus.Metric")
	}
	var m dto.Metric
	if err := metric.Write(&m); err != nil {
		t.Fatalf("read histogram: %v", err)
	}
	return m.GetHistogram().GetSampleCount()
}

func counterValue(t *testing.T, fn func(*dto.Metric) error) float64 {
	t.Helper()
	var m dto.Metric
	if err := fn(&m); err != nil {
		t.Fatalf("read metric: %v", err)
	}
	return m.GetCounter().GetValue()
}

func TestFraudMetricsHelpers(t *testing.T) {
	stageBefore := histogramCount(t, stageDuration.WithLabelValues("enrich"))
	observeStage("enrich", 0.015)
	if got := histogramCount(t, stageDuration.WithLabelValues("enrich")); got != stageBefore+1 {
		t.Fatalf("stage histogram samples = %d, want %d", got, stageBefore+1)
	}

	beforeApprove := counterValue(t, verdicts.WithLabelValues("approve", "false").Write)
	beforeDegraded := counterValue(t, verdicts.WithLabelValues("manual_review", "true").Write)
	countVerdict("approve", false)
	countVerdict("manual_review", true)
	if got := counterValue(t, verdicts.WithLabelValues("approve", "false").Write); got != beforeApprove+1 {
		t.Fatalf("approve counter = %v, want %v", got, beforeApprove+1)
	}
	if got := counterValue(t, verdicts.WithLabelValues("manual_review", "true").Write); got != beforeDegraded+1 {
		t.Fatalf("degraded counter = %v, want %v", got, beforeDegraded+1)
	}

	beforeRule := counterValue(t, reasons.WithLabelValues("fast_rules_passed").Write)
	beforeSem := counterValue(t, reasons.WithLabelValues("semantic_cache_hit").Write)
	countReasons([]string{"fast_rules_passed", "semantic_cache_hit:0.91"})
	if got := counterValue(t, reasons.WithLabelValues("fast_rules_passed").Write); got != beforeRule+1 {
		t.Fatalf("fast_rules_passed counter = %v, want %v", got, beforeRule+1)
	}
	if got := counterValue(t, reasons.WithLabelValues("semantic_cache_hit").Write); got != beforeSem+1 {
		t.Fatalf("semantic_cache_hit counter = %v, want %v", got, beforeSem+1)
	}

	riskBefore := histogramCount(t, riskScores)
	observeRiskScore(0)
	observeRiskScore(0.42)
	if got := histogramCount(t, riskScores); got != riskBefore+1 {
		t.Fatalf("risk score histogram samples = %d, want %d", got, riskBefore+1)
	}
}
