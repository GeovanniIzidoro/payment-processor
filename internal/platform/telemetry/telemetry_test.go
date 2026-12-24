package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestTraceEndpointURLAddsOTLPTracePath(t *testing.T) {
	tests := []struct {
		endpoint string
		want     string
	}{
		{endpoint: "http://jaeger:4318", want: "http://jaeger:4318/v1/traces"},
		{endpoint: "http://jaeger:4318/", want: "http://jaeger:4318/v1/traces"},
		{endpoint: "http://collector:4318/custom/v1/traces", want: "http://collector:4318/custom/v1/traces"},
	}
	for _, tt := range tests {
		t.Run(tt.endpoint, func(t *testing.T) {
			if got := traceEndpointURL(tt.endpoint); got != tt.want {
				t.Fatalf("traceEndpointURL(%q) = %q, want %q", tt.endpoint, got, tt.want)
			}
		})
	}
}

func TestTraceIDHeaderExposesCurrentTrace(t *testing.T) {
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatal(err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatal(err)
	}
	spanContext := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  spanID,
		Remote:  true,
	})
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	request = request.WithContext(trace.ContextWithSpanContext(context.Background(), spanContext))
	response := httptest.NewRecorder()

	TraceIDHeader(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(response, request)

	if got := response.Header().Get("X-Trace-ID"); got != traceID.String() {
		t.Fatalf("X-Trace-ID = %q, want %q", got, traceID.String())
	}
}

func TestTraceIDHeaderDoesNotSetHeaderWithoutTrace(t *testing.T) {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	TraceIDHeader(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(response, request)

	if got := response.Header().Get("X-Trace-ID"); got != "" {
		t.Fatalf("X-Trace-ID = %q, want empty", got)
	}
}
