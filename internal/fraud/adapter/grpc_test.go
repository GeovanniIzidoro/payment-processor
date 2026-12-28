package adapter

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/fraud/domain"
	"github.com/huncoding/payment-processor-course/internal/fraud/usecase"
	fraudv1 "github.com/huncoding/payment-processor-course/proto/gen/go/fraud/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type geoStub struct {
	country string
	err     error
}

func (g geoStub) CountryCode(_ context.Context, _ string) (string, error) {
	return g.country, g.err
}

func newTestFraudServer(leafValue float64) (*Server, *usecase.Pipeline) {
	model := &domain.TreeModel{
		Features: domain.FeatureCount,
		Trees: []domain.Tree{{
			Nodes: []domain.Node{{Left: -1, Value: leafValue}},
		}},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pipeline := usecase.NewPipeline(model, geoStub{country: "BR"}, nil, nil, logger, 1, time.Millisecond)
	return NewServer(pipeline, logger), pipeline
}

func TestServerScore(t *testing.T) {
	tests := []struct {
		name          string
		leafValue     float64
		req           *fraudv1.ScoreRequest
		cancelCtx     bool
		wantCode      codes.Code
		wantVerdict   fraudv1.Verdict
		wantDegraded  bool
		wantReasons   []string
		wantRiskScore float64
	}{
		{
			name:      "approves low risk attempt",
			leafValue: -40,
			req: &fraudv1.ScoreRequest{
				PaymentId:        "pay-1",
				AccountId:        "acct-1",
				CardFingerprint:  "fp-ok",
				AmountCents:      5000,
				Currency:         "BRL",
				ClientIp:         "127.0.0.1",
				MerchantCategory: "grocery",
				OccurredAtUnixMs: 1700000000000,
			},
			wantVerdict:   fraudv1.Verdict_VERDICT_APPROVE,
			wantDegraded:  false,
			wantReasons:   []string{"fast_rules_passed", "ml_score_confident"},
			wantRiskScore: 0,
		},
		{
			name:      "denies blocklisted card via fast rules",
			leafValue: -40,
			req: &fraudv1.ScoreRequest{
				PaymentId:       "pay-2",
				AccountId:       "acct-1",
				CardFingerprint: "fp_stolen_card_001",
				AmountCents:     5000,
			},
			wantVerdict:   fraudv1.Verdict_VERDICT_DENY,
			wantDegraded:  true,
			wantReasons:   []string{"card_blocklisted"},
			wantRiskScore: 1,
		},
		{
			name:      "routes high amount to manual review",
			leafValue: -40,
			req: &fraudv1.ScoreRequest{
				PaymentId:       "pay-3",
				AccountId:       "acct-1",
				CardFingerprint: "fp-high",
				AmountCents:     domain.MaxAmountCents + 1,
			},
			wantVerdict:   fraudv1.Verdict_VERDICT_MANUAL_REVIEW,
			wantDegraded:  true,
			wantReasons:   []string{"amount_above_hard_limit"},
			wantRiskScore: domain.DenyAbove,
		},
		{
			name:      "pipeline error maps to Internal",
			leafValue: -40,
			req: &fraudv1.ScoreRequest{
				PaymentId: "pay-4",
			},
			cancelCtx: true,
			wantCode:  codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, pipeline := newTestFraudServer(tt.leafValue)
			defer pipeline.Close()

			ctx := context.Background()
			if tt.cancelCtx {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}

			resp, err := srv.Score(ctx, tt.req)
			if tt.wantCode != codes.OK {
				if status.Code(err) != tt.wantCode {
					t.Fatalf("Score() code = %v, want %v (err=%v)", status.Code(err), tt.wantCode, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Score() error = %v", err)
			}
			if resp.GetVerdict() != tt.wantVerdict || resp.GetDegraded() != tt.wantDegraded {
				t.Fatalf("Score() = verdict:%v degraded:%t, want verdict:%v degraded:%t",
					resp.GetVerdict(), resp.GetDegraded(), tt.wantVerdict, tt.wantDegraded)
			}
			if !reflect.DeepEqual(resp.GetReasons(), tt.wantReasons) {
				t.Fatalf("Score() reasons = %#v, want %#v", resp.GetReasons(), tt.wantReasons)
			}
			if resp.GetRiskScore() != tt.wantRiskScore {
				t.Fatalf("Score() risk = %v, want %v", resp.GetRiskScore(), tt.wantRiskScore)
			}
		})
	}
}

func TestVerdictToProto(t *testing.T) {
	tests := []struct {
		verdict domain.Verdict
		want    fraudv1.Verdict
	}{
		{verdict: domain.VerdictApprove, want: fraudv1.Verdict_VERDICT_APPROVE},
		{verdict: domain.VerdictDeny, want: fraudv1.Verdict_VERDICT_DENY},
		{verdict: domain.VerdictManualReview, want: fraudv1.Verdict_VERDICT_MANUAL_REVIEW},
		{verdict: domain.Verdict("unknown"), want: fraudv1.Verdict_VERDICT_UNSPECIFIED},
	}

	for _, tt := range tests {
		t.Run(string(tt.verdict), func(t *testing.T) {
			if got := verdictToProto(tt.verdict); got != tt.want {
				t.Errorf("verdictToProto(%q) = %v, want %v", tt.verdict, got, tt.want)
			}
		})
	}
}
