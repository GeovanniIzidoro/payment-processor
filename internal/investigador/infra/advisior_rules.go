package infra

import (
	"context"
	"fmt"
	"strings"

	"github.com/firebase/genkit/go/genkit"
	"github.com/huncoding/payment-processor-course/internal/investigador/contextdata"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
)

// RuleBasedAdvisor investiga sem nenhum LLM, chama as mesmas ferramentas que um
// agente chamaria, em ordem fixa, pelo mesmo registro Genkit que o GenkitAdvisor
// usa, e deriva a recomendação de heurísticas simples; é o baseline offline
// contra o qual o advisor de LLM é comparado no curso.
type RuleBasedAdvisor struct {
	g *genkit.Genkit
}

func NewRuleBasedAdvisor(g *genkit.Genkit) *RuleBasedAdvisor {
	return &RuleBasedAdvisor{g: g}
}

// Investigate implements domain.Advisor.
func (a *RuleBasedAdvisor) Investigate(ctx context.Context, c domain.PaymentCase) (domain.Report, error) {
	ctx = contextdata.WithWorkspaceID(ctx, c.WorkspaceID)
	var transcript []string

	call := func(tool string, args map[string]any) string {
		t := genkit.LookupTool(a.g, tool)
		if t == nil {
			transcript = append(transcript, fmt.Sprintf("%s: tool not registered", tool))
			return ""
		}
		raw, err := t.RunRaw(ctx, args)
		if err != nil {
			transcript = append(transcript, fmt.Sprintf("%s: %v", tool, err))
			return ""
		}
		out, ok := raw.(string)
		if !ok {
			out = fmt.Sprint(raw)
		}
		transcript = append(transcript, fmt.Sprintf("%s -> %s", tool, firstLine(out)))
		return out
	}

	history := call("get_account_history", map[string]any{
		"account_id": c.AccountID,
		"limit":      10,
	})
	geo := call("geo_lookup", map[string]any{
		"ip": c.ClientIP,
	})
	patterns := call("search_fraud_patterns", map[string]any{
		"query": fmt.Sprintf("%s amount %d %s", c.MerchantCategory, c.AmountCents, geo),
		"limit": 3,
	})

	recommendation := domain.RecommendEscalate
	foreign := strings.Contains(geo, "country US") || strings.Contains(geo, "country AR")
	deniedBefore := strings.Count(history, "status=denied")
	deniedPattern := strings.Contains(patterns, `resolution="denied`)

	switch {
	case deniedBefore >= 2 && deniedPattern:
		recommendation = domain.RecommendDeny
	case !foreign && deniedBefore == 0 && c.RiskScore < 0.6:
		recommendation = domain.RecommendApprove
	}

	var signals []string
	if foreign {
		signals = append(signals, "foreign")
	}
	if deniedBefore > 0 {
		signals = append(signals, fmt.Sprintf("denied_before=%d", deniedBefore))
	}
	if deniedPattern {
		signals = append(signals, "denied_pattern")
	}

	summary := fmt.Sprintf(
		"payment_id=%s amount=%d currency=%s merchant_category=%s signals=[%s] patterns=%s recommendation=%s",
		c.PaymentID,
		c.AmountCents,
		c.Currency,
		c.MerchantCategory,
		strings.Join(signals, ", "),
		firstLine(patterns),
		recommendation,
	)

	return domain.Report{
		PaymentID:      c.PaymentID,
		Summary:        summary,
		SummaryPTBR:    fmt.Sprintf("Pagamento %s: valor %d %s. Categoria %s. Sinais: %s. Padrões relacionados: %s. Recomendação: %s.", c.PaymentID, c.AmountCents, c.Currency, c.MerchantCategory, strings.Join(signals, ", "), firstLine(patterns), recommendation),
		Recommendation: recommendation,
		ToolTranscript: transcript,
	}, nil
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx != -1 {
		return s[:idx]
	}
	return s
}
