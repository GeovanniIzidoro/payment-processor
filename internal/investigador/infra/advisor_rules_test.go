package infra

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"google.golang.org/grpc"
)

type advisorLedgerStub struct {
	ledgerv1.LedgerServiceClient
	entries []*ledgerv1.HistoryEntry
	err     error
}

func TestRuleBasedAdvisorHandlesMissingTools(t *testing.T) {
	g := genkit.Init(t.Context())
	report, err := NewRuleBasedAdvisor(g).Investigate(t.Context(), domain.PaymentCase{PaymentID: "pay-no-tools", RiskScore: .1})
	if err != nil {
		t.Fatalf("Investigate() error = %v", err)
	}
	if len(report.ToolTranscript) != 3 {
		t.Fatalf("transcript = %#v, want one entry for each missing tool", report.ToolTranscript)
	}
	for _, entry := range report.ToolTranscript {
		if !strings.Contains(entry, "tool not registered") {
			t.Errorf("missing-tool transcript entry = %q", entry)
		}
	}
}

func TestRuleBasedAdvisorRecordsToolErrorsAndNonStringOutputs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		nonString bool
	}{{name: "tool returns error"}, {name: "tool returns non-string", nonString: true}} {
		t.Run(tc.name, func(t *testing.T) {
			g := genkit.Init(t.Context())
			for _, name := range []string{"get_account_history", "geo_lookup", "search_fraud_patterns"} {
				defineRuleTestTool(g, name, tc.nonString)
			}
			report, err := NewRuleBasedAdvisor(g).Investigate(t.Context(), domain.PaymentCase{PaymentID: "pay-tools", RiskScore: .1})
			if err != nil {
				t.Fatalf("Investigate() error = %v", err)
			}
			if len(report.ToolTranscript) != 3 {
				t.Fatalf("transcript = %#v", report.ToolTranscript)
			}
			for _, entry := range report.ToolTranscript {
				if !strings.Contains(entry, "tool failed") && !strings.Contains(entry, "-> true") {
					t.Errorf("unexpected tool transcript %q", entry)
				}
			}
		})
	}
}

func defineRuleTestTool(g *genkit.Genkit, name string, nonString bool) {
	if nonString {
		switch name {
		case "get_account_history":
			genkit.DefineTool(g, name, "test", func(*ai.ToolContext, struct {
				AccountID string `json:"account_id"`
				Limit     int    `json:"limit"`
			}) (bool, error) {
				return true, nil
			})
		case "geo_lookup":
			genkit.DefineTool(g, name, "test", func(*ai.ToolContext, struct {
				IP string `json:"ip"`
			}) (bool, error) {
				return true, nil
			})
		default:
			genkit.DefineTool(g, name, "test", func(*ai.ToolContext, struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}) (bool, error) {
				return true, nil
			})
		}
		return
	}
	switch name {
	case "get_account_history":
		genkit.DefineTool(g, name, "test", func(*ai.ToolContext, struct {
			AccountID string `json:"account_id"`
			Limit     int    `json:"limit"`
		}) (string, error) {
			return "", errors.New("tool failed")
		})
	case "geo_lookup":
		genkit.DefineTool(g, name, "test", func(*ai.ToolContext, struct {
			IP string `json:"ip"`
		}) (string, error) {
			return "", errors.New("tool failed")
		})
	default:
		genkit.DefineTool(g, name, "test", func(*ai.ToolContext, struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}) (string, error) {
			return "", errors.New("tool failed")
		})
	}
}

func (s *advisorLedgerStub) GetAccountHistory(_ context.Context, _ *ledgerv1.GetAccountHistoryRequest, _ ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
	return &ledgerv1.GetAccountHistoryResponse{Entries: s.entries}, s.err
}

type advisorGeoStub struct {
	country string
	err     error
}

func (s *advisorGeoStub) CountryCode(context.Context, string) (string, error) {
	return s.country, s.err
}

type advisorPatternsStub struct {
	patterns []Pattern
	err      error
}

func (s *advisorPatternsStub) Search(context.Context, string, int) ([]Pattern, error) {
	return s.patterns, s.err
}

func TestRuleBasedAdvisorRecommendations(t *testing.T) {
	tests := []struct {
		name, country string
		denied        int
		deniedPattern bool
		want          string
	}{
		{name: "low risk domestic account approves", country: "BR", want: domain.RecommendApprove},
		{name: "foreign country escalates", country: "US", want: domain.RecommendEscalate},
		{name: "repeat denied activity and denied pattern rejects", country: "BR", denied: 2, deniedPattern: true, want: domain.RecommendDeny},
		{name: "one prior denial escalates", country: "BR", denied: 1, want: domain.RecommendEscalate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			g := genkit.Init(ctx)
			entries := make([]*ledgerv1.HistoryEntry, tt.denied)
			for i := range entries {
				entries[i] = &ledgerv1.HistoryEntry{Status: "denied"}
			}
			patterns := []Pattern{}
			if tt.deniedPattern {
				patterns = append(patterns, Pattern{Summary: "similar", Resolution: "denied after investigation"})
			}
			RegisterTools(g, &advisorLedgerStub{entries: entries}, &advisorGeoStub{country: tt.country}, &advisorPatternsStub{patterns: patterns})
			report, err := NewRuleBasedAdvisor(g).Investigate(ctx, domain.PaymentCase{WorkspaceID: "workspace-1", PaymentID: "pay-1", AccountID: "acct-1", AmountCents: 1000, Currency: "BRL", RiskScore: .1, ClientIP: "203.0.113.2", MerchantCategory: "crypto"})
			if err != nil {
				t.Fatalf("Investigate() error = %v", err)
			}
			if report.Recommendation != tt.want {
				t.Errorf("recommendation = %q, want %q; report=%s", report.Recommendation, tt.want, report.Summary)
			}
			if len(report.ToolTranscript) != 3 {
				t.Errorf("tool transcript has %d entries, want 3: %#v", len(report.ToolTranscript), report.ToolTranscript)
			}
			if report.PaymentID != "pay-1" {
				t.Errorf("payment ID = %q", report.PaymentID)
			}
		})
	}
}

func TestRuleBasedAdvisorContinuesWithToolErrorsAndRecordsThem(t *testing.T) {
	ctx := t.Context()
	g := genkit.Init(ctx)
	RegisterTools(g, &advisorLedgerStub{err: errors.New("ledger unavailable")}, &advisorGeoStub{err: errors.New("geo unavailable")}, &advisorPatternsStub{err: errors.New("vector store unavailable")})
	report, err := NewRuleBasedAdvisor(g).Investigate(ctx, domain.PaymentCase{PaymentID: "pay-err", RiskScore: .1})
	if err != nil {
		t.Fatalf("Investigate() error = %v; tool failures should be recorded for agent review", err)
	}
	if report.Recommendation != domain.RecommendApprove {
		t.Errorf("recommendation = %q, want current fallback behavior approve", report.Recommendation)
	}
	for _, name := range []string{"get_account_history", "geo_lookup", "search_fraud_patterns"} {
		found := false
		for _, entry := range report.ToolTranscript {
			if entry != "" && len(entry) >= len(name) && entry[:len(name)] == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("tool error missing from transcript: %s in %#v", name, report.ToolTranscript)
		}
	}
}
