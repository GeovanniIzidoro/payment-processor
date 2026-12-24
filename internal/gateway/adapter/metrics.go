package adapter

import (
	"net/http"
	"strconv"
	"time"

	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	httpDuration = metrics.NewHistogram(
		"gateway_http_request_duration_seconds",
		"HTTP request duration at the public edge.",
		"route", "method", "code")

	sseClients = metrics.NewGauge(
		"gateway_sse_clients",
		"Currently connected SSE subscribers.")

	authMailFailures = metrics.NewCounter(
		"gateway_auth_mail_delivery_failures_total",
		"Failed account verification and password reset email deliveries.",
		"operation")
)

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func instrumented(route string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		start := time.Now()
		next(rec, r)
		httpDuration.With(prometheus.Labels{
			"route":  route,
			"method": r.Method,
			"code":   strconv.Itoa(rec.code),
		}).Observe(time.Since(start).Seconds())
	}
}

func trackSSE(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sseClients.With(prometheus.Labels{}).Inc()
		defer sseClients.With(prometheus.Labels{}).Dec()
		next(w, r)
	}
}

func metricsHandler() http.Handler {
	return metrics.Handler()
}
