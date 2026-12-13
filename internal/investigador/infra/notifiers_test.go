package infra

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

func TestSlackNotifierPostsReport(t *testing.T) {
	received := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = true
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request = %s %s content-type=%q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if !strings.Contains(body["text"], "pay-1") || !strings.Contains(body["text"], "Recommendation: deny") || !strings.Contains(body["text"], "signals found") {
			t.Errorf("Slack text = %q", body["text"])
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	n := NewSlackNotifier(server.URL)
	if err := n.Notify(context.Background(), domain.Report{PaymentID: "pay-1", Recommendation: domain.RecommendDeny, Summary: "signals found"}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !received {
		t.Fatal("webhook did not receive request")
	}
}

func TestSlackNotifierReturnsHTTPAndRequestErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	if err := NewSlackNotifier(server.URL).Notify(context.Background(), domain.Report{}); err == nil || !strings.Contains(err.Error(), "status 502") {
		t.Fatalf("Notify() error = %v, want status error", err)
	}
	server.Close()
	if err := NewSlackNotifier("://bad-url").Notify(context.Background(), domain.Report{}); err == nil || !strings.Contains(err.Error(), "build request") {
		t.Fatalf("Notify() error = %v, want request construction error", err)
	}
	wantErr := errors.New("marshal failed")
	n := NewSlackNotifier("http://example.test")
	n.marshal = func(any) ([]byte, error) { return nil, wantErr }
	if err := n.Notify(context.Background(), domain.Report{}); !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "slack: marshal") {
		t.Fatalf("Notify() error = %v, want marshal error", err)
	}
}

func TestResendNotifierSendsAuthenticatedEmail(t *testing.T) {
	received := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = true
		if r.Method != http.MethodPost || r.URL.Path != "/emails" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body struct {
			From    string   `json:"from"`
			To      []string `json:"to"`
			Subject string   `json:"subject"`
			Text    string   `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.From != "ops@example.test" || len(body.To) != 1 || body.To[0] != "analyst@example.test" || !strings.Contains(body.Subject, "pay-2") || !strings.Contains(body.Text, "approve") {
			t.Errorf("email payload = %#v", body)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	n := NewResendNotifier("test-key", "ops@example.test", "analyst@example.test")
	n.endpoint = server.URL + "/emails"
	if err := n.Notify(context.Background(), domain.Report{PaymentID: "pay-2", Recommendation: domain.RecommendApprove, Summary: "review report"}); err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if !received {
		t.Fatal("Resend endpoint did not receive request")
	}
}

func TestResendNotifierReturnsHTTPAndContextErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	n := NewResendNotifier("key", "from", "to")
	n.endpoint = server.URL
	err := n.Notify(context.Background(), domain.Report{})
	server.Close()
	if err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("Notify() error = %v, want status error", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = NewSlackNotifier("http://127.0.0.1:1").Notify(ctx, domain.Report{})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("Notify() error = %v, want canceled request", err)
	}
	n.endpoint = "://bad-url"
	if err = n.Notify(context.Background(), domain.Report{}); err == nil || !strings.Contains(err.Error(), "resend: build request") {
		t.Fatalf("Notify() error = %v, want request construction error", err)
	}
	n.marshal = func(any) ([]byte, error) { return nil, errors.New("marshal failed") }
	if err = n.Notify(context.Background(), domain.Report{}); err == nil || !strings.Contains(err.Error(), "resend: marshal") {
		t.Fatalf("Notify() error = %v, want marshal error", err)
	}
	n.marshal = json.Marshal
	n.endpoint = "http://127.0.0.1:1"
	if err = n.Notify(ctx, domain.Report{}); err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "resend: request") {
		t.Fatalf("Notify() error = %v, want canceled request", err)
	}
}
