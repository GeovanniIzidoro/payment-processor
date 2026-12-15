package infra

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
	fraudv1 "github.com/huncoding/payment-processor-course/proto/gen/go/fraud/v1"
	"google.golang.org/grpc"
)

type fraudServiceClientStub struct {
	fraudv1.FraudServiceClient
	response *fraudv1.ScoreResponse
	err      error
	request  *fraudv1.ScoreRequest
}

func (s *fraudServiceClientStub) Score(_ context.Context, req *fraudv1.ScoreRequest, _ ...grpc.CallOption) (*fraudv1.ScoreResponse, error) {
	s.request = req
	return s.response, s.err
}

func TestFraudClientScoreMapsRequestAndResponse(t *testing.T) {
	occurred := time.UnixMilli(1700000000123).UTC()
	tests := []struct {
		name       string
		verdict    fraudv1.Verdict
		wantStatus string
	}{
		{name: "approve", verdict: fraudv1.Verdict_VERDICT_APPROVE, wantStatus: domain.StatusApproved},
		{name: "deny", verdict: fraudv1.Verdict_VERDICT_DENY, wantStatus: domain.StatusDenied},
		{name: "manual review", verdict: fraudv1.Verdict_VERDICT_MANUAL_REVIEW, wantStatus: domain.StatusManualReview},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fraudServiceClientStub{
				response: &fraudv1.ScoreResponse{
					Verdict:   tt.verdict,
					RiskScore: 0.75,
					Reasons:   []string{"model_risk"},
					Degraded:  true,
				},
			}
			scorer := NewFraudClient(client)
			charge := domain.Charge{
				AccountID:        "acct-1",
				CardFingerprint:  "fp-1",
				AmountCents:      1250,
				Currency:         "BRL",
				ClientIP:         "192.0.2.1",
				MerchantCategory: "retail",
				OccurredAt:       occurred,
			}

			got, err := scorer.Score(context.Background(), "payment-1", charge)
			if err != nil {
				t.Fatalf("Score() error = %v", err)
			}
			if got.Status != tt.wantStatus || got.RiskScore != 0.75 || !reflect.DeepEqual(got.Reasons, []string{"model_risk"}) || !got.Degraded {
				t.Fatalf("Score() = %#v", got)
			}
			req := client.request
			if req.GetPaymentId() != "payment-1" || req.GetAccountId() != charge.AccountID ||
				req.GetCardFingerprint() != charge.CardFingerprint || req.GetAmountCents() != charge.AmountCents ||
				req.GetCurrency() != charge.Currency || req.GetClientIp() != charge.ClientIP ||
				req.GetMerchantCategory() != charge.MerchantCategory || req.GetOccurredAtUnixMs() != occurred.UnixMilli() {
				t.Fatalf("Score() request = %#v", req)
			}
		})
	}
}

func TestFraudClientScoreWrapsErrors(t *testing.T) {
	tests := []struct {
		name     string
		response *fraudv1.ScoreResponse
		err      error
	}{
		{name: "grpc failure", err: errors.New("service unavailable")},
		{name: "unspecified verdict", response: &fraudv1.ScoreResponse{Verdict: fraudv1.Verdict_VERDICT_UNSPECIFIED}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fraudServiceClientStub{response: tt.response, err: tt.err}
			_, err := NewFraudClient(client).Score(context.Background(), "payment-1", domain.Charge{})
			if err == nil {
				t.Fatal("Score() error = nil, want error")
			}
			if tt.err != nil && !errors.Is(err, tt.err) {
				t.Fatalf("Score() error = %v, want wrapped error %v", err, tt.err)
			}
		})
	}
}

func TestVerdictToStatus(t *testing.T) {
	tests := []struct {
		verdict fraudv1.Verdict
		want    string
		wantErr bool
	}{
		{verdict: fraudv1.Verdict_VERDICT_APPROVE, want: domain.StatusApproved},
		{verdict: fraudv1.Verdict_VERDICT_DENY, want: domain.StatusDenied},
		{verdict: fraudv1.Verdict_VERDICT_MANUAL_REVIEW, want: domain.StatusManualReview},
		{verdict: fraudv1.Verdict_VERDICT_UNSPECIFIED, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.verdict.String(), func(t *testing.T) {
			got, err := verdictToStatus(tt.verdict)
			if tt.wantErr {
				if err == nil {
					t.Fatal("verdictToStatus() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("verdictToStatus() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("verdictToStatus() = %q, want %q", got, tt.want)
			}
		})
	}
}
