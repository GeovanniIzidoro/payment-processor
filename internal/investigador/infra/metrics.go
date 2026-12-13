package infra

import (
	"context"
	"time"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/huncoding/payment-processor-course/internal/investigador/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	investigationDuration = metrics.NewHistogram(
		"investigator_investigation_duration_seconds",
		"Duration of one investigation by advisor kind.",
		"advisor")

	recommendations = metrics.NewCounter(
		"investigator_recommendations_total",
		"Final recommendations produced by investigations.",
		"recommendation")
)

// TimedAdvisor decorates any Advisor with a duration histogram. The
// use case stays free of instrumentation concerns.
type TimedAdvisor struct {
	kind  string
	inner usecase.Advisor
}

// NewTimedAdvisor wraps an advisor, labeling metrics with kind.
func NewTimedAdvisor(kind string, inner usecase.Advisor) *TimedAdvisor {
	return &TimedAdvisor{kind: kind, inner: inner}
}

// Investigate delegates and observes.
func (t *TimedAdvisor) Investigate(ctx context.Context, c domain.PaymentCase) (domain.Report, error) {
	start := time.Now()
	report, err := t.inner.Investigate(ctx, c)
	investigationDuration.With(prometheus.Labels{"advisor": t.kind}).
		Observe(time.Since(start).Seconds())
	return report, err
}

// MetricsNotifier counts recommendations as a regular notifier, so
// the use case needs no metrics knowledge at all.
type MetricsNotifier struct{}

// NewMetricsNotifier builds the counter notifier.
func NewMetricsNotifier() *MetricsNotifier {
	return &MetricsNotifier{}
}

// Notify increments the recommendation counter.
func (n *MetricsNotifier) Notify(_ context.Context, report domain.Report) error {
	recommendations.With(prometheus.Labels{"recommendation": report.Recommendation}).Inc()
	return nil
}
