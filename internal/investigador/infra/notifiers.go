package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

// SlackNotifier posts the final report to an incoming webhook.
type SlackNotifier struct {
	webhookURL string
	client     *http.Client
}

type ResendNotifier struct {
	apiKey string
	from   string
	to     string
	client *http.Client
}

func NewResendNotifier(apiKey, from, to string) *ResendNotifier {
	return &ResendNotifier{apiKey: apiKey, from: from, to: to, client: &http.Client{Timeout: 5 * time.Second}}
}

// NewSlackNotifier wires the webhook.
func NewSlackNotifier(webhookURL string) *SlackNotifier {
	return &SlackNotifier{
		webhookURL: webhookURL,
		client:     &http.Client{Timeout: 5 * time.Second},
	}
}

// Notify posts a compact message with the recommendation.
func (n *SlackNotifier) Notify(ctx context.Context, report domain.Report) error {
	text := fmt.Sprintf("Fraud review resolved for payment %s\nRecommendation: %s\n%s",
		report.PaymentID, report.Recommendation, report.Summary)

	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return fmt.Errorf("slack: marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("slack: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("slack: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("slack: status %d", resp.StatusCode)
	}
	return nil
}

func (n *ResendNotifier) Notify(ctx context.Context, report domain.Report) error {
	body, err := json.Marshal(map[string]any{
		"from":    n.from,
		"to":      []string{n.to},
		"subject": fmt.Sprintf("Fraud review resolved: payment %s", report.PaymentID),
		"text": fmt.Sprintf("Recommendation: %s\n\n%s",
			report.Recommendation, report.Summary),
	})
	if err != nil {
		return fmt.Errorf("resend: marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("resend: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+n.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("resend: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend: status %d", resp.StatusCode)
	}
	return nil
}
