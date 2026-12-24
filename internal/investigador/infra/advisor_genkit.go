package infra

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/huncoding/payment-processor-course/internal/investigador/contextdata"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

const systemPrompt = `You are a payment fraud analyst. Investigate the
case using the available tools before concluding. Always call geo_lookup
without arguments; the tool securely supplies the case IP. Use the result before making a location-based
assessment. If the tool says the country is unavailable, do not infer one.
Always check the account history and search for similar historical patterns. The amount_display
field is the authoritative human-readable transaction amount; amount_cents is
in minor units. Do not convert or restate the transaction amount in your summary.
Focus the summary on risk signals and evidence from the tools. Return a concise English summary and a faithful Brazilian Portuguese translation of that same summary. Preserve IDs, amounts, evidence, uncertainty, and recommendation without adding facts.`

type investigatorOutput struct {
	Summary        string `json:"summary" jsonschema_description:"A short report of the investigation findings"`
	SummaryPTBR    string `json:"summary_pt_br" jsonschema_description:"Faithful Brazilian Portuguese translation of summary; preserve facts, IDs, amounts and uncertainty"`
	Recommendation string `json:"recommendation" jsonschema_description:"One of: approve, deny, escalate_to_human"`
}

type GenkitAdvisor struct {
	g        *genkit.Genkit
	model    string
	marshal  func(any) ([]byte, error)
	generate advisorGenerator
}

type advisorGenerator func(context.Context, *genkit.Genkit, string, string, string, []ai.ToolRef) (*investigatorOutput, *ai.ModelResponse, error)

func NewGenkitAdvisor(g *genkit.Genkit, model string) *GenkitAdvisor {
	return &GenkitAdvisor{
		g:        g,
		model:    model,
		marshal:  json.Marshal,
		generate: generateInvestigatorOutput,
	}
}

func (a *GenkitAdvisor) Investigate(ctx context.Context, c domain.PaymentCase) (domain.Report, error) {
	ctx = contextdata.WithWorkspaceID(ctx, c.WorkspaceID)
	ctx = contextdata.WithClientIP(ctx, c.ClientIP)
	c.ClientIP = ""
	promptCase := struct {
		domain.PaymentCase
		AmountDisplay string `json:"amount_display"`
	}{
		PaymentCase:   c,
		AmountDisplay: fmt.Sprintf("%s %d.%02d", c.Currency, c.AmountCents/100, c.AmountCents%100),
	}
	caseJSON, err := a.marshal(promptCase)
	if err != nil {
		return domain.Report{}, err
	}

	tools := []ai.ToolRef{
		genkit.LookupTool(a.g, "get_account_history"),
		genkit.LookupTool(a.g, "geo_lookup"),
		genkit.LookupTool(a.g, "search_fraud_patterns"),
	}

	out, resp, err := a.generate(ctx, a.g, a.model, systemPrompt, "Investigate this payment flagged for manual review:\n"+string(caseJSON), tools)
	if err != nil {
		return domain.Report{}, err
	}
	if out == nil {
		return domain.Report{}, fmt.Errorf("genkit advisor: no output returned from model")
	}

	return domain.Report{
		Summary: fmt.Sprintf("Verified amount: %s. AI assessment: %s",
			promptCase.AmountDisplay, out.Summary),
		SummaryPTBR: fmt.Sprintf("Valor verificado: %s. Análise da IA: %s",
			promptCase.AmountDisplay, out.SummaryPTBR),
		Recommendation: out.Recommendation,
		PaymentID:      c.PaymentID,
		ToolTranscript: toolTranscript(resp),
	}, nil
}

func generateInvestigatorOutput(ctx context.Context, g *genkit.Genkit, model, system, prompt string, tools []ai.ToolRef) (*investigatorOutput, *ai.ModelResponse, error) {
	return genkit.GenerateData[investigatorOutput](ctx, g,
		ai.WithModelName(model),
		ai.WithSystem(system),
		ai.WithPrompt(prompt),
		ai.WithTools(tools...),
		ai.WithMaxTurns(8))
}

func toolTranscript(resp *ai.ModelResponse) []string {
	var out []string
	if resp == nil {
		return out
	}
	for _, msg := range resp.History() {
		for _, part := range msg.Content {
			switch {
			case part.ToolRequest != nil:
				out = append(out, fmt.Sprintf("%s(%v)", part.ToolRequest.Name, part.ToolRequest.Input))
			case part.ToolResponse != nil:
				out = append(out, fmt.Sprintf("%s -> %v", part.ToolResponse.Name, part.ToolResponse.Output))
			}
		}
	}
	return out
}
