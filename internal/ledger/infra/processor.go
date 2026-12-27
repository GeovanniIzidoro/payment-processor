package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
)

type FakeProcessor struct {
	logger *slog.Logger
}

func (f FakeProcessor) Charge(ctx context.Context, paymentID string, c domain.Charge) (usecase.ProcessorResult, error) {
	time.Sleep(5 * time.Millisecond)
	f.logger.Info("FakeProcessor: charge", slog.String("paymentID", paymentID))

	return usecase.ProcessorResult{Reference: "fake_" + paymentID, Status: "succeeded"}, nil
}

type StripeProcessor struct {
	apiKey string
	client *http.Client
}

func NewStripeProcessor(apiKey string) *StripeProcessor {
	return &StripeProcessor{apiKey: apiKey, client: &http.Client{Timeout: 10 * time.Second}}
}

type stripePaymentIntent struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (s StripeProcessor) Charge(ctx context.Context, paymentID string, c domain.Charge) (usecase.ProcessorResult, error) {
	form := url.Values{}
	form.Set("amount", strconv.FormatInt(c.AmountCents, 10))
	form.Set("confirm", "true")
	form.Set("payment_method", "pm_card_visa")
	form.Set("automatic_payment_methods[enabled]", "true")
	form.Set("automatic_payment_methods[allow_redirects]", "never")
	form.Set("metadata[payment_id]", paymentID)
	form.Set("currency", normalizeCurrency(c.Currency))

	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.stripe.com/v1/payment_intents", bytes.NewBufferString(form.Encode()))
	if err != nil {
		return usecase.ProcessorResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", paymentID)

	resp, err := s.client.Do(req)
	if err != nil {
		return usecase.ProcessorResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: unexpected status code: %d", resp.StatusCode)
	}
	var intent stripePaymentIntent
	if err := json.NewDecoder(resp.Body).Decode(&intent); err != nil {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: decode payment intent: %w", err)
	}
	if intent.ID == "" || intent.Status == "" {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: payment intent response missing id or status")
	}
	if intent.Status != "succeeded" {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: payment intent %s is not succeeded (status %s)", intent.ID, intent.Status)
	}

	return usecase.ProcessorResult{Reference: intent.ID, Status: intent.Status}, nil
}

// Retrieve returns the current Stripe state for a previously persisted intent.
func (s StripeProcessor) Retrieve(ctx context.Context, reference string) (usecase.ProcessorResult, error) {
	endpoint := "https://api.stripe.com/v1/payment_intents/" + url.PathEscape(reference)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return usecase.ProcessorResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	resp, err := s.client.Do(req)
	if err != nil {
		return usecase.ProcessorResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: retrieve unexpected status code: %d", resp.StatusCode)
	}
	var intent stripePaymentIntent
	if err := json.NewDecoder(resp.Body).Decode(&intent); err != nil {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: decode payment intent: %w", err)
	}
	if intent.ID != reference || intent.Status == "" {
		return usecase.ProcessorResult{}, fmt.Errorf("stripe: invalid payment intent response")
	}
	return usecase.ProcessorResult{Reference: intent.ID, Status: intent.Status}, nil
}

// FindPaymentIntentByPaymentID is a recovery path for legacy rows or a lost
// POST response. Search is eventually consistent, so callers must not use an
// empty result as proof that no Stripe object was created.
func (s StripeProcessor) FindPaymentIntentByPaymentID(ctx context.Context, paymentID string) (usecase.ProcessorResult, bool, error) {
	query := `metadata["payment_id"]:"` + strings.ReplaceAll(paymentID, `"`, `\"`) + `"`
	endpoint := "https://api.stripe.com/v1/payment_intents/search?" + url.Values{"query": {query}, "limit": {"2"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return usecase.ProcessorResult{}, false, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	resp, err := s.client.Do(req)
	if err != nil {
		return usecase.ProcessorResult{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return usecase.ProcessorResult{}, false, fmt.Errorf("stripe: search unexpected status code: %d", resp.StatusCode)
	}
	var result struct {
		Data []stripePaymentIntent `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return usecase.ProcessorResult{}, false, fmt.Errorf("stripe: decode search results: %w", err)
	}
	if len(result.Data) == 0 {
		return usecase.ProcessorResult{}, false, nil
	}
	if len(result.Data) > 1 {
		return usecase.ProcessorResult{}, false, fmt.Errorf("stripe: multiple PaymentIntents match payment %s", paymentID)
	}
	return usecase.ProcessorResult{Reference: result.Data[0].ID, Status: result.Data[0].Status}, true, nil
}

func NewFakeProcessor(logger *slog.Logger) *FakeProcessor {
	return &FakeProcessor{logger: logger}
}

func normalizeCurrency(c string) string {
	if c == "" {
		return "brl"
	}
	out := make([]byte, 0, len(c))
	for i := 0; i < len(c); i++ {
		ch := c[i]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		out = append(out, ch)
	}
	return string(out)
}
