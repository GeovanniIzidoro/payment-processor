package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMetricConstructors(t *testing.T) {
	registry := prometheus.NewRegistry()
	histogram := NewHistogram("constructor_test_histogram", "Histogram test", "kind")
	counter := NewCounter("constructor_test_counter", "Counter test", "kind")
	gauge := NewGauge("constructor_test_gauge", "Gauge test", "kind")

	for name, collector := range map[string]prometheus.Collector{
		"histogram": histogram,
		"counter":   counter,
		"gauge":     gauge,
	} {
		if err := registry.Register(collector); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}

	histogram.WithLabelValues("test").Observe(0.5)
	counter.WithLabelValues("test").Inc()
	gauge.WithLabelValues("test").Set(4)

	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	if len(families) != 3 {
		t.Fatalf("metric families = %d, want 3", len(families))
	}
}

func TestNewGaugeFuncRegistersGauge(t *testing.T) {
	name := "payment_processor_test_dynamic_gauge"
	NewGaugeFunc(name, "Dynamic gauge test", func() float64 { return 7 })

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		if got := family.GetMetric()[0].GetGauge().GetValue(); got != 7 {
			t.Fatalf("gauge value = %v, want 7", got)
		}
		return
	}
	t.Fatalf("metric %q was not registered", name)
}

func TestCounterConstructorRegistersMetric(t *testing.T) {
	name := "payment_processor_test_registered_counter"
	counter := NewCounter(name, "Registered counter test", "kind")
	counter.WithLabelValues("mail").Inc()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	for _, family := range families {
		if family.GetName() == name && family.GetMetric()[0].GetCounter().GetValue() == 1 {
			return
		}
	}
	t.Fatalf("metric %q was not registered", name)
}

func TestHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("Handler() status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestUnaryServerInterceptor(t *testing.T) {
	interceptor := UnaryServerInterceptor()
	method := "/test.Service/Call"

	t.Run("success preserves response", func(t *testing.T) {
		want := "response"
		got, err := interceptor(context.Background(), "request", &grpc.UnaryServerInfo{FullMethod: method},
			func(context.Context, interface{}) (interface{}, error) { return want, nil })
		if err != nil || got != want {
			t.Fatalf("interceptor result = (%v, %v), want (%q, nil)", got, err, want)
		}
	})

	t.Run("error preserves response and error", func(t *testing.T) {
		wantResponse := "partial"
		wantErr := status.Error(codes.InvalidArgument, "bad request")
		got, err := interceptor(context.Background(), "request", &grpc.UnaryServerInfo{FullMethod: method},
			func(context.Context, interface{}) (interface{}, error) { return wantResponse, wantErr })
		if got != wantResponse || !errors.Is(err, wantErr) || status.Code(err) != codes.InvalidArgument {
			t.Fatalf("interceptor result = (%v, %v), want (%q, %v)", got, err, wantResponse, wantErr)
		}
	})

	metric := grpcHandled.WithLabelValues(method, codes.InvalidArgument.String())
	var got dto.Metric
	if err := metric.Write(&got); err != nil {
		t.Fatalf("read handled metric: %v", err)
	}
	if got.GetCounter().GetValue() < 1 {
		t.Fatalf("handled counter = %v, want at least 1", got.GetCounter().GetValue())
	}
}
