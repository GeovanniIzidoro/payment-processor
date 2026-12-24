package infra

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/mcp"

	"github.com/huncoding/payment-processor-course/internal/fraud/infra"
	"github.com/huncoding/payment-processor-course/internal/investigador/contextdata"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
)

// GeoResolver is re-exported here to avoid a dependency loop between investigator and fraud packages.
type GeoResolver interface {
	CountryCode(ctx context.Context, ip string) (string, error)
}

type PatternStore interface {
	Search(ctx context.Context, query string, limit int) ([]Pattern, error)
}

type Pattern struct {
	Summary    string
	Resolution string
	Similarity float64
}

type accountHistoryInput struct {
	AccountID string `json:"account_id" jsonschema_description:"Account ID to fetch history for"`
	Limit     int32  `json:"limit,omitempty" jsonschema_description:"Maximum number of past payments to return, defaults to 10"`
}

type geoLookupInput struct {
	IP string `json:"ip" jsonschema_description:"IP address to resolve to a country code"`
}

type searchPatternsInput struct {
	Query string `json:"query" jsonschema_description:"Investigation query describing the payment case"`
	Limit int    `json:"limit,omitempty" jsonschema_description:"Maximum number of matching patterns to return"`
}

// RegisterTools registers investigator tools in Genkit to serve both the stdio MCP server and the in-process agent loop.
func RegisterTools(g *genkit.Genkit, ledger ledgerv1.LedgerServiceClient, geo GeoResolver, patterns PatternStore) {
	genkit.DefineTool(
		g,
		"get_account_history",
		"Retrieves the recent payment history for an account to inspect past velocity and merchant categories",
		func(ctx *ai.ToolContext, in accountHistoryInput) (string, error) {
			workspaceID := contextdata.WorkspaceID(ctx)
			if workspaceID == "" {
				return "", errors.New("workspace_id missing from investigator context")
			}
			limit := in.Limit
			if limit <= 0 {
				limit = 10
			}

			resp, err := ledger.GetAccountHistory(ctx, &ledgerv1.GetAccountHistoryRequest{
				AccountId:   in.AccountID,
				WorkspaceId: workspaceID,
				Limit:       limit,
			})
			if err != nil {
				return "", fmt.Errorf("get account history: %w", err)
			}

			if len(resp.GetEntries()) == 0 {
				return "no previous payments found for this account", nil
			}

			var sb strings.Builder
			for _, entry := range resp.GetEntries() {
				fmt.Fprintf(&sb, "payment=%s amount_cents=%d currency=%s status=%s mcc=%s\n",
					entry.GetPaymentId(),
					entry.GetAmountCents(),
					entry.GetCurrency(),
					entry.GetStatus(),
					entry.GetMerchantCategory(),
				)
			}

			return sb.String(), nil
		},
	)

	genkit.DefineTool(g, "geo_lookup",
		"Resolves the current payment IP to a country code without exposing it in model-visible tool arguments.",
		func(ctx *ai.ToolContext, in geoLookupInput) (string, error) {
			ip := in.IP
			if ip == "" {
				ip = contextdata.ClientIP(ctx)
			}
			code, err := geo.CountryCode(ctx, ip)
			if err != nil {
				return "", fmt.Errorf("geo lookup failed: %w", err)
			}
			if code == "ZZ" {
				return "client IP is private or local; country is unavailable and must not be inferred", nil
			}
			return fmt.Sprintf("client IP resolves to country %s", code), nil
		})

	genkit.DefineTool(g, "search_fraud_patterns",
		"Searches historical fraud cases similar to a text description and returns how they were resolved.",
		func(ctx *ai.ToolContext, in searchPatternsInput) (string, error) {
			limit := in.Limit
			if limit == 0 {
				limit = 3
			}
			results, err := patterns.Search(ctx, in.Query, limit)
			if err != nil {
				return "", fmt.Errorf("pattern search failed: %w", err)
			}
			if len(results) == 0 {
				return "no similar historical cases found", nil
			}
			var b strings.Builder
			for _, p := range results {
				fmt.Fprintf(&b, "case=%q resolution=%q\n", p.Summary, p.Resolution)
			}
			return b.String(), nil
		})
}

func NewMCPServer(
	g *genkit.Genkit,
	ledger ledgerv1.LedgerServiceClient,
	geo GeoResolver,
	patterns PatternStore) *mcp.GenkitMCPServer {
	RegisterTools(g, ledger, geo, patterns)

	return mcp.NewMCPServer(g, mcp.MCPServerOptions{
		Name:    "fraud-investigator",
		Version: "1.0.0",
	})
}

var _ GeoResolver = (*infra.StaticGeoResolver)(nil)
