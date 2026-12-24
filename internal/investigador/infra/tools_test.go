package infra_test

import (
	"context"
	"testing"

	"github.com/firebase/genkit/go/genkit"
	"github.com/huncoding/payment-processor-course/internal/investigador/contextdata"
	"github.com/huncoding/payment-processor-course/internal/investigador/infra"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type fakeLedgerClient struct {
	ledgerv1.LedgerServiceClient
	historyFn func(ctx context.Context, in *ledgerv1.GetAccountHistoryRequest, opts ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error)
}

func (f *fakeLedgerClient) GetAccountHistory(ctx context.Context, in *ledgerv1.GetAccountHistoryRequest, opts ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
	if f.historyFn != nil {
		return f.historyFn(ctx, in, opts...)
	}
	return &ledgerv1.GetAccountHistoryResponse{}, nil
}

type fakeGeoResolver struct{}

func (f *fakeGeoResolver) CountryCode(_ context.Context, _ string) (string, error) {
	return "BR", nil
}

type fakePatternStore struct{}

func (f *fakePatternStore) Search(_ context.Context, _ string, _ int) ([]infra.Pattern, error) {
	return nil, nil
}

func TestRegisterTools_GetAccountHistory(t *testing.T) {
	t.Run("returns empty message when no history found", func(t *testing.T) {
		ctx := contextdata.WithWorkspaceID(t.Context(), "workspace-1")
		g := genkit.Init(ctx)

		fakeLedger := &fakeLedgerClient{
			historyFn: func(_ context.Context, in *ledgerv1.GetAccountHistoryRequest, _ ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
				assert.Equal(t, "acc_123", in.AccountId)
				assert.Equal(t, "workspace-1", in.WorkspaceId)
				assert.Equal(t, int32(10), in.Limit)
				return &ledgerv1.GetAccountHistoryResponse{Entries: nil}, nil
			},
		}

		infra.RegisterTools(g, fakeLedger, &fakeGeoResolver{}, &fakePatternStore{})

		tool := genkit.LookupTool(g, "get_account_history")
		require.NotNil(t, tool)

		out, err := tool.RunRaw(ctx, map[string]any{
			"account_id": "acc_123",
		})
		require.NoError(t, err)
		assert.Equal(t, "no previous payments found for this account", out)
	})

	t.Run("formats entries correctly", func(t *testing.T) {
		ctx := contextdata.WithWorkspaceID(t.Context(), "workspace-2")
		g := genkit.Init(ctx)

		fakeLedger := &fakeLedgerClient{
			historyFn: func(_ context.Context, in *ledgerv1.GetAccountHistoryRequest, _ ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
				assert.Equal(t, "acc_456", in.AccountId)
				assert.Equal(t, "workspace-2", in.WorkspaceId)
				assert.Equal(t, int32(5), in.Limit)
				return &ledgerv1.GetAccountHistoryResponse{
					Entries: []*ledgerv1.HistoryEntry{
						{
							PaymentId:        "pay_1",
							AmountCents:      5000,
							Currency:         "BRL",
							Status:           "approved",
							MerchantCategory: "electronics",
							ClientIp:         "192.168.1.1",
						},
					},
				}, nil
			},
		}

		infra.RegisterTools(g, fakeLedger, &fakeGeoResolver{}, &fakePatternStore{})

		tool := genkit.LookupTool(g, "get_account_history")
		require.NotNil(t, tool)

		out, err := tool.RunRaw(ctx, map[string]any{
			"account_id": "acc_456",
			"limit":      5,
		})
		require.NoError(t, err)
		assert.Equal(t, "payment=pay_1 amount_cents=5000 currency=BRL status=approved mcc=electronics ip=192.168.1.1\n", out)
	})

	t.Run("returns error when ledger client fails", func(t *testing.T) {
		ctx := contextdata.WithWorkspaceID(t.Context(), "workspace-3")
		g := genkit.Init(ctx)

		fakeLedger := &fakeLedgerClient{
			historyFn: func(_ context.Context, in *ledgerv1.GetAccountHistoryRequest, _ ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
				return nil, assert.AnError
			},
		}

		infra.RegisterTools(g, fakeLedger, &fakeGeoResolver{}, &fakePatternStore{})

		tool := genkit.LookupTool(g, "get_account_history")
		require.NotNil(t, tool)

		_, err := tool.RunRaw(ctx, map[string]any{"account_id": "acc-err"})
		assert.Error(t, err)
	})

	t.Run("fails closed when workspace is absent", func(t *testing.T) {
		ctx := t.Context()
		g := genkit.Init(ctx)
		fakeLedger := &fakeLedgerClient{historyFn: func(context.Context, *ledgerv1.GetAccountHistoryRequest, ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
			t.Fatal("Ledger was called without a workspace")
			return nil, nil
		}}
		infra.RegisterTools(g, fakeLedger, &fakeGeoResolver{}, &fakePatternStore{})
		tool := genkit.LookupTool(g, "get_account_history")
		require.NotNil(t, tool)

		_, err := tool.RunRaw(ctx, map[string]any{"account_id": "acc-123"})
		require.ErrorContains(t, err, "workspace_id missing")
	})
}

func TestRegisterTools_GeoLookup(t *testing.T) {
	ctx := t.Context()
	g := genkit.Init(ctx)

	infra.RegisterTools(g, &fakeLedgerClient{}, &fakeGeoResolver{}, &fakePatternStore{})

	tool := genkit.LookupTool(g, "geo_lookup")
	require.NotNil(t, tool)

	out, err := tool.RunRaw(ctx, map[string]any{"ip": "203.0.113.1"})
	require.NoError(t, err)
	assert.Equal(t, "ip 203.0.113.1 resolves to country BR", out)
}

type patternStoreWithData struct{}

func (p *patternStoreWithData) Search(_ context.Context, _ string, _ int) ([]infra.Pattern, error) {
	return []infra.Pattern{
		{Summary: "card testing burst", Resolution: "denied"},
	}, nil
}

func TestRegisterTools_SearchFraudPatterns(t *testing.T) {
	ctx := t.Context()

	t.Run("empty patterns found", func(t *testing.T) {
		g := genkit.Init(ctx)
		infra.RegisterTools(g, &fakeLedgerClient{}, &fakeGeoResolver{}, &fakePatternStore{})

		tool := genkit.LookupTool(g, "search_fraud_patterns")
		require.NotNil(t, tool)

		out, err := tool.RunRaw(ctx, map[string]any{"query": "unknown pattern"})
		require.NoError(t, err)
		assert.Equal(t, "no similar historical cases found", out)
	})

	t.Run("returns matched patterns", func(t *testing.T) {
		g := genkit.Init(ctx)
		infra.RegisterTools(g, &fakeLedgerClient{}, &fakeGeoResolver{}, &patternStoreWithData{})

		tool := genkit.LookupTool(g, "search_fraud_patterns")
		require.NotNil(t, tool)

		out, err := tool.RunRaw(ctx, map[string]any{"query": "card testing", "limit": 2})
		require.NoError(t, err)
		assert.Contains(t, out, `case="card testing burst"`)
		assert.Contains(t, out, `resolution="denied"`)
	})
}

func TestNewMCPServer(t *testing.T) {
	ctx := t.Context()
	g := genkit.Init(ctx)

	srv := infra.NewMCPServer(g, &fakeLedgerClient{}, &fakeGeoResolver{}, &fakePatternStore{})
	require.NotNil(t, srv)
}
