package domain

import "time"

// PaymentCase is the input assembled from the payment event.
type PaymentCase struct {
	EventID          string    `json:"event_id"`
	WorkspaceID      string    `json:"workspace_id"`
	TraceParent      string    `json:"traceparent"`
	PaymentID        string    `json:"payment_id"`
	AccountID        string    `json:"account_id"`
	AmountCents      int64     `json:"amount_cents"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	RiskScore        float64   `json:"risk_score"`
	Reasons          []string  `json:"reasons"`
	ClientIP         string    `json:"client_ip"`
	MerchantCategory string    `json:"merchant_category"`
	OccurredAt       time.Time `json:"occurred_at"`
}

const (
	RecommendApprove  = "approve"
	RecommendDeny     = "deny"
	RecommendEscalate = "escalate_to_human"
)

type Report struct {
	PaymentID      string
	Summary        string
	SummaryPTBR    string
	Recommendation string

	// ToolTranscript records every tool call made during the
	// investigation, for auditability of the agent behavior.
	ToolTranscript []string
}

type ProgressStep struct {
	WorkspaceID string    `json:"workspace_id"`
	TraceParent string    `json:"traceparent"`
	PaymentID   string    `json:"payment_id"`
	Step        string    `json:"step"`
	Detail      string    `json:"detail"`
	At          time.Time `json:"at"`
}
