package infra

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

type processorRoundTripper func(*http.Request) (*http.Response, error)

func (f processorRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestNormalizeCurrency(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: "brl"},
		{input: "BRL", want: "brl"},
		{input: "USD", want: "usd"},
		{input: "bRl", want: "brl"},
		{input: "US-D", want: "us-d"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := normalizeCurrency(tt.input); got != tt.want {
				t.Errorf("normalizeCurrency(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestStripeProcessorCharge(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		wantErr    bool
	}{
		{name: "accepts successful response", statusCode: http.StatusOK},
		{name: "rejects non-success response", statusCode: http.StatusPaymentRequired, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			processor := &StripeProcessor{apiKey: "test-key"}
			processor.client = &http.Client{Transport: processorRoundTripper(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.String() != "https://api.stripe.com/v1/payment_intents" {
					t.Errorf("request = %s %s, want Stripe payment intent POST", req.Method, req.URL)
				}
				if got := req.Header.Get("Authorization"); got != "Bearer test-key" {
					t.Errorf("Authorization = %q, want test key", got)
				}
				if got := req.Header.Get("Idempotency-Key"); got != "payment-1" {
					t.Errorf("Idempotency-Key = %q, want payment-1", got)
				}
				if got := req.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
					t.Errorf("Content-Type = %q", got)
				}
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Errorf("read request body: %v", err)
				}
				form, err := url.ParseQuery(string(body))
				if err != nil {
					t.Errorf("parse request body: %v", err)
				}
				for key, want := range map[string]string{
					"amount":                             "1250",
					"confirm":                            "true",
					"currency":                           "brl",
					"metadata[payment_id]":               "payment-1",
					"payment_method":                     "pm_card_visa",
					"automatic_payment_methods[enabled]": "true",
					"automatic_payment_methods[allow_redirects]": "never",
				} {
					if got := form.Get(key); got != want {
						t.Errorf("form[%q] = %q, want %q", key, got, want)
					}
				}
				return &http.Response{
					StatusCode: tt.statusCode,
					Body:       io.NopCloser(strings.NewReader("")),
					Header:     make(http.Header),
					Request:    req,
				}, nil
			})}

			err := processor.Charge(context.Background(), "payment-1", domain.Charge{
				AmountCents: 1250,
				Currency:    "BRL",
			})
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "unexpected status code: 402") {
					t.Fatalf("Charge() error = %v, want status error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Charge() error = %v", err)
			}
		})
	}
}

func TestStripeProcessorChargeReturnsTransportError(t *testing.T) {
	wantErr := errors.New("network unavailable")
	processor := &StripeProcessor{
		apiKey: "test-key",
		client: &http.Client{Transport: processorRoundTripper(func(*http.Request) (*http.Response, error) {
			return nil, wantErr
		})},
	}

	err := processor.Charge(context.Background(), "payment-1", domain.Charge{AmountCents: 100, Currency: "USD"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Charge() error = %v, want %v", err, wantErr)
	}
}
