package infra

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

func TestGenkitAdvisorBuildsVerifiedReportAndTranscript(t *testing.T) {
	ctx := t.Context()
	g := genkit.Init(ctx)
	RegisterTools(g, &advisorLedgerStub{}, &advisorGeoStub{country: "BR"}, &advisorPatternsStub{})
	var seenPrompt string
	genkit.DefineModelAction(g, "test/mock", &ai.ModelOptions{Supports: &ai.ModelSupports{Tools: true, Multiturn: true, SystemRole: true, Constrained: ai.ConstrainedSupportAll}}, func(_ context.Context, req *ai.ModelRequest, _ any, _ ai.ModelStreamCallback) (*ai.ModelResponse, error) {
		for _, msg := range req.Messages {
			for _, part := range msg.Content {
				seenPrompt += part.Text
			}
		}
		return &ai.ModelResponse{
			Request: &ai.ModelRequest{Messages: []*ai.Message{{Content: []*ai.Part{{ToolRequest: &ai.ToolRequest{Name: "geo_lookup", Input: map[string]any{"ip": "198.51.100.9"}}}, {ToolResponse: &ai.ToolResponse{Name: "geo_lookup", Output: "country GB"}}}}}},
			Message: &ai.Message{Content: []*ai.Part{ai.NewTextPart(`{"summary":"foreign IP observed","summary_pt_br":"IP estrangeiro observado","recommendation":"escalate_to_human"}`)}},
		}, nil
	})
	report, err := NewGenkitAdvisor(g, "test/mock").Investigate(ctx, domain.PaymentCase{PaymentID: "pay-gemini", AccountID: "acct", AmountCents: 7500, Currency: "BRL", Status: "manual_review"})
	if err != nil {
		t.Fatalf("Investigate() error = %v", err)
	}
	if report.PaymentID != "pay-gemini" || report.Recommendation != domain.RecommendEscalate {
		t.Fatalf("report = %#v", report)
	}
	if !strings.Contains(report.Summary, "Verified amount: BRL 75.00") || !strings.Contains(report.Summary, "foreign IP observed") {
		t.Errorf("verified summary = %q", report.Summary)
	}
	if !strings.Contains(report.SummaryPTBR, "Valor verificado: BRL 75.00") || !strings.Contains(report.SummaryPTBR, "IP estrangeiro observado") {
		t.Errorf("Portuguese summary = %q", report.SummaryPTBR)
	}
	if !strings.Contains(seenPrompt, `"amount_display":"BRL 75.00"`) {
		t.Errorf("prompt did not include formatted authoritative amount: %q", seenPrompt)
	}
	if len(report.ToolTranscript) != 2 || !strings.Contains(report.ToolTranscript[0], "geo_lookup(") || report.ToolTranscript[1] != "geo_lookup -> country GB" {
		t.Errorf("transcript = %#v", report.ToolTranscript)
	}
}

func TestGenkitAdvisorReturnsModelError(t *testing.T) {
	ctx := t.Context()
	g := genkit.Init(ctx)
	RegisterTools(g, &advisorLedgerStub{}, &advisorGeoStub{country: "BR"}, &advisorPatternsStub{})
	wantErr := errors.New("model unavailable")
	genkit.DefineModelAction(g, "test/failing", &ai.ModelOptions{Supports: &ai.ModelSupports{Tools: true, Multiturn: true, SystemRole: true, Constrained: ai.ConstrainedSupportAll}}, func(context.Context, *ai.ModelRequest, any, ai.ModelStreamCallback) (*ai.ModelResponse, error) {
		return nil, wantErr
	})
	_, err := NewGenkitAdvisor(g, "test/failing").Investigate(ctx, domain.PaymentCase{PaymentID: "pay-err"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Investigate() error = %v, want %v", err, wantErr)
	}
}

func TestGenkitAdvisorReturnsPromptMarshalError(t *testing.T) {
	wantErr := errors.New("prompt serialization failed")
	a := NewGenkitAdvisor(nil, "unused")
	a.marshal = func(any) ([]byte, error) { return nil, wantErr }
	_, err := a.Investigate(context.Background(), domain.PaymentCase{PaymentID: "pay-marshal"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Investigate() error = %v, want %v", err, wantErr)
	}
}

func TestGenkitAdvisorRejectsNilModelOutput(t *testing.T) {
	ctx := t.Context()
	a := NewGenkitAdvisor(genkit.Init(ctx), "unused")
	a.generate = func(context.Context, *genkit.Genkit, string, string, string, []ai.ToolRef) (*investigatorOutput, *ai.ModelResponse, error) {
		return nil, nil, nil
	}
	_, err := a.Investigate(ctx, domain.PaymentCase{PaymentID: "pay-nil"})
	if err == nil || !strings.Contains(err.Error(), "no output returned") {
		t.Fatalf("Investigate() error = %v, want missing output error", err)
	}
}

func TestGenkitAdvisorRejectsEmptyStructuredOutput(t *testing.T) {
	ctx := t.Context()
	g := genkit.Init(ctx)
	RegisterTools(g, &advisorLedgerStub{}, &advisorGeoStub{country: "BR"}, &advisorPatternsStub{})
	genkit.DefineModelAction(g, "test/empty", &ai.ModelOptions{Supports: &ai.ModelSupports{Tools: true, Multiturn: true, SystemRole: true, Constrained: ai.ConstrainedSupportAll}}, func(context.Context, *ai.ModelRequest, any, ai.ModelStreamCallback) (*ai.ModelResponse, error) {
		return &ai.ModelResponse{Message: &ai.Message{Content: []*ai.Part{ai.NewTextPart("null")}}}, nil
	})
	_, err := NewGenkitAdvisor(g, "test/empty").Investigate(ctx, domain.PaymentCase{PaymentID: "pay-empty"})
	if err == nil {
		t.Fatal("Investigate() error = nil, want empty structured output error")
	}
}

func TestToolTranscriptHandlesNilAndEmptyResponses(t *testing.T) {
	if got := toolTranscript(nil); len(got) != 0 {
		t.Fatalf("nil response transcript = %#v", got)
	}
	got := toolTranscript(&ai.ModelResponse{Message: &ai.Message{Content: []*ai.Part{ai.NewTextPart("text"), {ToolRequest: &ai.ToolRequest{Name: "history", Input: map[string]string{"account": "a"}}}, {ToolResponse: &ai.ToolResponse{Name: "history", Output: "empty"}}}}})
	if len(got) != 2 || !strings.HasPrefix(got[0], "history(") || got[1] != "history -> empty" {
		t.Fatalf("tool transcript = %#v", got)
	}
}
