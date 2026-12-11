package adapter

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatusRecorder(t *testing.T) {
	t.Run("records status and flushes", func(t *testing.T) {
		base := httptest.NewRecorder()
		rec := &statusRecorder{ResponseWriter: base}
		rec.WriteHeader(http.StatusAccepted)
		rec.Flush()
		if rec.code != http.StatusAccepted || base.Code != http.StatusAccepted {
			t.Fatalf("recorded/base status = %d/%d, want %d", rec.code, base.Code, http.StatusAccepted)
		}
	})
	t.Run("flush without flusher", func(t *testing.T) {
		base := &plainResponseWriter{header: make(http.Header)}
		rec := &statusRecorder{ResponseWriter: base}
		rec.Flush()
		if base.code != 0 {
			t.Fatalf("status = %d, want untouched", base.code)
		}
	})
}

func TestInstrumented(t *testing.T) {
	t.Run("records default success code", func(t *testing.T) {
		rec := httptest.NewRecorder()
		instrumented("/test", func(http.ResponseWriter, *http.Request) {})(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != 200 {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
	t.Run("records explicitly written status", func(t *testing.T) {
		rec := httptest.NewRecorder()
		instrumented("/test", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot)
		})(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != http.StatusTeapot {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusTeapot)
		}
	})
}

func TestTrackSSE(t *testing.T) {
	called := false
	rec := httptest.NewRecorder()
	trackSSE(func(http.ResponseWriter, *http.Request) {
		called = true
	})(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !called {
		t.Fatal("SSE handler was not called")
	}
}

func TestMetricsHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	metricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}
