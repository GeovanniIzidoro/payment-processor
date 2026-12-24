package infra_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/firebase/genkit/go/genkit"
	googlegenai "github.com/firebase/genkit/go/plugins/googlegenai"
	fraudinfra "github.com/huncoding/payment-processor-course/internal/fraud/infra"
	"github.com/huncoding/payment-processor-course/internal/investigador/contextdata"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/huncoding/payment-processor-course/internal/investigador/infra"
)

// Run explicitly with RUN_GEMINI_INTEGRATION=1. It sends only synthetic data
// to Gemini and never creates a payment or writes to the database.
func TestGeminiInvestigationWithPrivateIP(t *testing.T) {
	if os.Getenv("RUN_GEMINI_INTEGRATION") != "1" {
		t.Skip("set RUN_GEMINI_INTEGRATION=1 to call Gemini")
	}
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Fatal("GEMINI_API_KEY is required for this integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	g := genkit.Init(ctx, genkit.WithPlugins(&googlegenai.GoogleAI{APIKey: key}))
	resolver := fraudinfra.NewStaticGeoResolver()
	geoCtx := contextdata.WithWorkspaceID(ctx, "synthetic-gemini-smoke")
	infra.RegisterTools(g, &fakeLedgerClient{}, resolver, &fakePatternStore{})
	advisor := infra.NewGenkitAdvisor(g, "googleai/gemini-3.5-flash-lite")
	report, err := advisor.Investigate(geoCtx, domain.PaymentCase{
		WorkspaceID: "synthetic-gemini-smoke", PaymentID: "synthetic-gemini-smoke",
		AccountID: "synthetic-account", AmountCents: 7650000, Currency: "BRL",
		Status: "manual_review", RiskScore: .72, Reasons: []string{"ambiguous_score_manual_review"},
		ClientIP: "172.18.0.1", MerchantCategory: "gift_cards", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("Gemini tool-flow integration failed: %v", err)
	}
	if strings.TrimSpace(report.Summary) == "" || report.Recommendation == "" {
		t.Fatalf("Gemini returned incomplete investigation: %#v", report)
	}
	transcript := strings.Join(report.ToolTranscript, "\n")
	geoCalled := strings.Contains(transcript, "geo_lookup(")
	geoSucceeded := strings.Contains(transcript, "geo_lookup ->") && strings.Contains(transcript, "country is unavailable")
	if !geoCalled || !geoSucceeded {
		t.Fatalf("Gemini must call geo_lookup and receive its result before concluding; called=%t succeeded=%t transcript=%s", geoCalled, geoSucceeded, transcript)
	}
	if !strings.Contains(strings.ToLower(report.Summary), "unavailable") {
		t.Fatalf("Gemini summary did not use the unavailable-country result: %q", report.Summary)
	}
	t.Logf("Gemini called geo_lookup, received the private-IP result, and concluded: %s", report.Summary)
}
