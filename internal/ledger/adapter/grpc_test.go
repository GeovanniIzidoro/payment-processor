package adapter

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type repoStub struct {
	lookupResult domain.Result
	lookupFound  bool
	lookupClash  bool
	lookupErr    error
	persistErr   error

	historyRows []usecase.HistoryEntry
	historyErr  error

	reviewRows []usecase.ReviewEntry
	reviewErr  error

	recentRows []usecase.PaymentEntry
	recentErr  error

	createdAccount   usecase.AccountEntry
	createAccountErr error
	accountRows      []usecase.AccountEntry
	accountsErr      error

	reviewCase    usecase.ReviewCase
	reviewFound   bool
	reviewCaseErr error
	applyApplied  bool
	applyErr      error
}

func (r *repoStub) FindIdempotencyKey(_ context.Context, _, _, _ string) (domain.Result, bool, bool, error) {
	return r.lookupResult, r.lookupFound, r.lookupClash, r.lookupErr
}

func (*repoStub) EnsureAccountAccess(context.Context, string, string, string) error { return nil }

func (r *repoStub) PersistDecision(_ context.Context, _ usecase.PersistCommand) error {
	return r.persistErr
}

func (r *repoStub) AccountHistory(_ context.Context, _, _ string, _ int) ([]usecase.HistoryEntry, error) {
	return r.historyRows, r.historyErr
}

func (r *repoStub) ListReviews(_ context.Context, _, _ string, _ int, _ *usecase.Cursor) ([]usecase.ReviewEntry, error) {
	return r.reviewRows, r.reviewErr
}

func (r *repoStub) RecentPayments(_ context.Context, _ string, _ int, _ *usecase.Cursor) ([]usecase.PaymentEntry, error) {
	return r.recentRows, r.recentErr
}

func (r *repoStub) CreateAccount(_ context.Context, _, _, _ string) (usecase.AccountEntry, error) {
	return r.createdAccount, r.createAccountErr
}

func (r *repoStub) ListAccounts(_ context.Context, _ string, _ int, _ *usecase.Cursor) ([]usecase.AccountEntry, error) {
	return r.accountRows, r.accountsErr
}

func (r *repoStub) ReviewCase(_ context.Context, _, _ string) (usecase.ReviewCase, bool, error) {
	return r.reviewCase, r.reviewFound, r.reviewCaseErr
}

func (r *repoStub) ApplyDecision(_ context.Context, _ usecase.DecisionCommand) (bool, error) {
	return r.applyApplied, r.applyErr
}

type fraudStub struct {
	decision domain.Decision
	err      error
}

func (f *fraudStub) Score(_ context.Context, _ string, _ domain.Charge) (domain.Decision, error) {
	return f.decision, f.err
}

type processorStub struct {
	err error
}

func (p *processorStub) Charge(_ context.Context, _ string, _ domain.Charge) (usecase.ProcessorResult, error) {
	return usecase.ProcessorResult{Reference: "pi_test", Status: "succeeded"}, p.err
}

func newTestServer(repo usecase.Repository, fraud usecase.FraudScorer, processor usecase.PaymentProcessor) *Server {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewServer(usecase.NewAuthorizer(repo, fraud, processor, logger))
}

func TestServerAuthorize(t *testing.T) {
	tests := []struct {
		name     string
		req      *ledgerv1.AuthorizeRequest
		repo     *repoStub
		fraud    *fraudStub
		wantCode codes.Code
		wantResp *ledgerv1.AuthorizeResponse
	}{
		{
			name: "approved payment",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey:   "key-1",
				AccountId:        "acct-1",
				CardFingerprint:  "fp-1",
				AmountCents:      1200,
				Currency:         "BRL",
				ClientIp:         "127.0.0.1",
				MerchantCategory: "grocery",
			},
			repo:  &repoStub{},
			fraud: &fraudStub{decision: domain.Decision{Status: domain.StatusApproved, RiskScore: 0.12, Reasons: []string{"fast_rules_passed"}}},
			wantResp: &ledgerv1.AuthorizeResponse{
				Status:    ledgerv1.PaymentStatus_PAYMENT_STATUS_APPROVED,
				RiskScore: 0.12,
				Reasons:   []string{"fast_rules_passed"},
				Replayed:  false,
			},
		},
		{
			name: "replayed decision",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-2",
				AccountId:      "acct-1",
				AmountCents:    500,
			},
			repo: &repoStub{
				lookupFound: true,
				lookupResult: domain.Result{
					PaymentID: "pay-existing",
					Decision:  domain.Decision{Status: domain.StatusDenied, RiskScore: 0.99, Reasons: []string{"blocklist"}},
				},
			},
			fraud: &fraudStub{},
			wantResp: &ledgerv1.AuthorizeResponse{
				PaymentId: "pay-existing",
				Status:    ledgerv1.PaymentStatus_PAYMENT_STATUS_DENIED,
				RiskScore: 0.99,
				Reasons:   []string{"blocklist"},
				Replayed:  true,
			},
		},
		{
			name: "invalid amount returns InvalidArgument",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-3",
				AccountId:      "acct-1",
				AmountCents:    0,
			},
			repo:     &repoStub{},
			fraud:    &fraudStub{},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "missing account returns InvalidArgument",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-4",
				AmountCents:    500,
			},
			repo:     &repoStub{},
			fraud:    &fraudStub{},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "invalid account UUID returns InvalidArgument",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-4b",
				AccountId:      "not-a-uuid",
				AmountCents:    500,
				Currency:       "BRL",
			},
			repo:     &repoStub{persistErr: domain.ErrInvalidAccountID},
			fraud:    &fraudStub{decision: domain.Decision{Status: domain.StatusDenied}},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "invalid currency returns InvalidArgument",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-4c",
				AccountId:      "acct-1",
				AmountCents:    500,
				Currency:       "X",
			},
			repo:     &repoStub{persistErr: domain.ErrInvalidCurrency},
			fraud:    &fraudStub{decision: domain.Decision{Status: domain.StatusDenied}},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "idempotency conflict returns AlreadyExists",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-5",
				AccountId:      "acct-1",
				AmountCents:    500,
			},
			repo:     &repoStub{lookupClash: true},
			fraud:    &fraudStub{},
			wantCode: codes.AlreadyExists,
		},
		{
			name: "unexpected repository failure returns Internal",
			req: &ledgerv1.AuthorizeRequest{
				IdempotencyKey: "key-6",
				AccountId:      "acct-1",
				AmountCents:    500,
			},
			repo:     &repoStub{lookupErr: errors.New("db down")},
			fraud:    &fraudStub{},
			wantCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.WorkspaceId = "workspace-1"
			srv := newTestServer(tt.repo, tt.fraud, &processorStub{})
			resp, err := srv.Authorize(context.Background(), tt.req)
			if tt.wantCode != codes.OK {
				if status.Code(err) != tt.wantCode {
					t.Fatalf("Authorize() code = %v, want %v (err=%v)", status.Code(err), tt.wantCode, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Authorize() error = %v", err)
			}
			if tt.wantResp.PaymentId != "" && resp.GetPaymentId() != tt.wantResp.PaymentId {
				t.Errorf("PaymentId = %q, want %q", resp.GetPaymentId(), tt.wantResp.PaymentId)
			}
			if tt.wantResp.PaymentId == "" && resp.GetPaymentId() == "" {
				t.Error("PaymentId is empty, want generated ID")
			}
			if resp.GetStatus() != tt.wantResp.Status || resp.GetRiskScore() != tt.wantResp.RiskScore ||
				!reflect.DeepEqual(resp.GetReasons(), tt.wantResp.Reasons) || resp.GetReplayed() != tt.wantResp.Replayed {
				t.Fatalf("Authorize() resp = %#v, want %#v", resp, tt.wantResp)
			}
		})
	}
}

func TestServerGetAccountHistory(t *testing.T) {
	occurred := time.UnixMilli(1700000000123).UTC()

	t.Run("maps history entries", func(t *testing.T) {
		srv := newTestServer(&repoStub{
			historyRows: []usecase.HistoryEntry{
				{
					PaymentID:        "pay-1",
					AmountCents:      2500,
					Currency:         "BRL",
					Status:           domain.StatusApproved,
					MerchantCategory: "travel",
					ClientIP:         "127.0.0.1",
					OccurredAt:       occurred,
				},
			},
		}, &fraudStub{}, &processorStub{})

		resp, err := srv.GetAccountHistory(context.Background(), &ledgerv1.GetAccountHistoryRequest{
			AccountId:   "acct-1",
			Limit:       10,
			WorkspaceId: "workspace-1",
		})
		if err != nil {
			t.Fatalf("GetAccountHistory() error = %v", err)
		}
		if len(resp.GetEntries()) != 1 {
			t.Fatalf("entries len = %d, want 1", len(resp.GetEntries()))
		}
		e := resp.GetEntries()[0]
		if e.GetPaymentId() != "pay-1" || e.GetAmountCents() != 2500 || e.GetCurrency() != "BRL" ||
			e.GetStatus() != domain.StatusApproved || e.GetMerchantCategory() != "travel" ||
			e.GetClientIp() != "127.0.0.1" || e.GetOccurredAtUnixMs() != occurred.UnixMilli() {
			t.Fatalf("entry = %#v", e)
		}
	})

	t.Run("repository error returns Internal", func(t *testing.T) {
		srv := newTestServer(&repoStub{historyErr: errors.New("query failed")}, &fraudStub{}, &processorStub{})
		_, err := srv.GetAccountHistory(context.Background(), &ledgerv1.GetAccountHistoryRequest{AccountId: "acct-1", WorkspaceId: "workspace-1"})
		if status.Code(err) != codes.Internal {
			t.Fatalf("GetAccountHistory() code = %v, want Internal", status.Code(err))
		}
	})
}

func TestServerAccounts(t *testing.T) {
	created := time.UnixMilli(1700000000000).UTC()
	account := usecase.AccountEntry{AccountID: "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6", OwnerName: "Primary account", Currency: "BRL", CreatedAt: created}
	srv := newTestServer(&repoStub{createdAccount: account, accountRows: []usecase.AccountEntry{account}}, &fraudStub{}, &processorStub{})

	createdAccount, err := srv.CreateAccount(context.Background(), &ledgerv1.CreateAccountRequest{OwnerName: "Primary account", Currency: "BRL", WorkspaceId: "workspace-1"})
	if err != nil || createdAccount.GetAccountId() != account.AccountID || createdAccount.GetOwnerName() != account.OwnerName || createdAccount.GetCurrency() != account.Currency || createdAccount.GetCreatedAtUnixMs() != created.UnixMilli() {
		t.Fatalf("CreateAccount() = %+v, error = %v", createdAccount, err)
	}

	accounts, err := srv.ListAccounts(context.Background(), &ledgerv1.ListAccountsRequest{Limit: 25, WorkspaceId: "workspace-1"})
	if err != nil || len(accounts.GetAccounts()) != 1 || accounts.GetAccounts()[0].GetAccountId() != account.AccountID {
		t.Fatalf("ListAccounts() = %+v, error = %v", accounts, err)
	}
}

func TestServerCreateAccountValidation(t *testing.T) {
	srv := newTestServer(&repoStub{}, &fraudStub{}, &processorStub{})
	_, err := srv.CreateAccount(context.Background(), &ledgerv1.CreateAccountRequest{OwnerName: "", Currency: "BRL", WorkspaceId: "workspace-1"})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("CreateAccount() code = %v, want InvalidArgument", status.Code(err))
	}
}

func TestServerListReviews(t *testing.T) {
	created := time.UnixMilli(1700000001000).UTC()
	updated := time.UnixMilli(1700000002000).UTC()

	t.Run("maps review entries", func(t *testing.T) {
		srv := newTestServer(&repoStub{
			reviewRows: []usecase.ReviewEntry{
				{
					PaymentID:        "pay-1",
					AccountID:        "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6",
					AccountName:      "Primary account",
					Status:           "resolved",
					Report:           "looks safe",
					Recommendation:   "approve",
					Decision:         "approved",
					DecideBy:         "alice",
					AmountCents:      9900,
					Currency:         "USD",
					MerchantCategory: "electronics",
					RiskScore:        0.73,
					CreatedAt:        created,
					UpdatedAt:        updated,
				},
			},
		}, &fraudStub{}, &processorStub{})

		resp, err := srv.ListReviews(context.Background(), &ledgerv1.ListReviewsRequest{Status: "resolved", Limit: 5, WorkspaceId: "workspace-1"})
		if err != nil {
			t.Fatalf("ListReviews() error = %v", err)
		}
		if len(resp.GetReviews()) != 1 {
			t.Fatalf("reviews len = %d, want 1", len(resp.GetReviews()))
		}
		rv := resp.GetReviews()[0]
		if rv.GetPaymentId() != "pay-1" || rv.GetAccountId() != "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6" || rv.GetAccountName() != "Primary account" || rv.GetStatus() != "resolved" || rv.GetReport() != "looks safe" ||
			rv.GetRecommendation() != "approve" || rv.GetDecision() != "approved" || rv.GetDecidedBy() != "alice" ||
			rv.GetAmountCents() != 9900 || rv.GetCurrency() != "USD" || rv.GetMerchantCategory() != "electronics" || rv.GetRiskScore() != 0.73 ||
			rv.GetCreatedAtUnixMs() != created.UnixMilli() || rv.GetUpdatedAtUnixMs() != updated.UnixMilli() {
			t.Fatalf("review = %#v", rv)
		}
	})

	t.Run("invalid status returns InvalidArgument", func(t *testing.T) {
		srv := newTestServer(&repoStub{}, &fraudStub{}, &processorStub{})
		_, err := srv.ListReviews(context.Background(), &ledgerv1.ListReviewsRequest{Status: "bogus", WorkspaceId: "workspace-1"})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("ListReviews() code = %v, want InvalidArgument", status.Code(err))
		}
	})
}

func TestServerDecideReview(t *testing.T) {
	tests := []struct {
		name     string
		req      *ledgerv1.DecideReviewRequest
		repo     *repoStub
		wantCode codes.Code
		wantResp *ledgerv1.DecideReviewResponse
	}{
		{
			name: "decides review successfully",
			req: &ledgerv1.DecideReviewRequest{
				PaymentId: "pay-1",
				Decision:  domain.StatusApproved,
				Operator:  "alice",
			},
			repo: &repoStub{
				reviewFound:  true,
				reviewCase:   usecase.ReviewCase{PaymentID: "pay-1", ReviewStatus: "resolved", Recommendation: "approve", AccountID: "acct-1", AmountCents: 1000},
				applyApplied: true,
			},
			wantResp: &ledgerv1.DecideReviewResponse{
				PaymentId:              "pay-1",
				Status:                 domain.StatusApproved,
				FollowedRecommendation: true,
			},
		},
		{
			name:     "invalid decision returns InvalidArgument",
			req:      &ledgerv1.DecideReviewRequest{PaymentId: "pay-1", Decision: "maybe"},
			repo:     &repoStub{},
			wantCode: codes.InvalidArgument,
		},
		{
			name:     "missing review returns NotFound",
			req:      &ledgerv1.DecideReviewRequest{PaymentId: "pay-1", Decision: domain.StatusDenied},
			repo:     &repoStub{reviewFound: false},
			wantCode: codes.NotFound,
		},
		{
			name: "already decided returns AlreadyExists",
			req:  &ledgerv1.DecideReviewRequest{PaymentId: "pay-1", Decision: domain.StatusDenied},
			repo: &repoStub{
				reviewFound: true,
				reviewCase:  usecase.ReviewCase{PaymentID: "pay-1", ReviewStatus: "closed"},
			},
			wantCode: codes.AlreadyExists,
		},
		{
			name:     "repository failure returns Internal",
			req:      &ledgerv1.DecideReviewRequest{PaymentId: "pay-1", Decision: domain.StatusDenied},
			repo:     &repoStub{reviewCaseErr: errors.New("db error")},
			wantCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.WorkspaceId = "workspace-1"
			tt.req.Reason = "decision reason"
			srv := newTestServer(tt.repo, &fraudStub{}, &processorStub{})
			resp, err := srv.DecideReview(context.Background(), tt.req)
			if tt.wantCode != codes.OK {
				if status.Code(err) != tt.wantCode {
					t.Fatalf("DecideReview() code = %v, want %v (err=%v)", status.Code(err), tt.wantCode, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecideReview() error = %v", err)
			}
			if resp.GetPaymentId() != tt.wantResp.PaymentId || resp.GetStatus() != tt.wantResp.Status ||
				resp.GetFollowedRecommendation() != tt.wantResp.FollowedRecommendation {
				t.Fatalf("DecideReview() resp = %#v, want %#v", resp, tt.wantResp)
			}
		})
	}
}

func TestServerGetRecentPayments(t *testing.T) {
	created := time.UnixMilli(1700000003000).UTC()

	t.Run("maps recent payments", func(t *testing.T) {
		srv := newTestServer(&repoStub{
			recentRows: []usecase.PaymentEntry{
				{
					PaymentID:        "pay-1",
					AccountID:        "acct-1",
					AmountCents:      3300,
					Currency:         "BRL",
					Status:           domain.StatusManualReview,
					RiskScore:        0.55,
					Reasons:          []string{"ambiguous"},
					MerchantCategory: "gift_cards",
					CreatedAt:        created,
				},
			},
		}, &fraudStub{}, &processorStub{})

		resp, err := srv.GetRecentPayments(context.Background(), &ledgerv1.GetRecentPaymentsRequest{Limit: 5, WorkspaceId: "workspace-1"})
		if err != nil {
			t.Fatalf("GetRecentPayments() error = %v", err)
		}
		if len(resp.GetPayments()) != 1 {
			t.Fatalf("payments len = %d, want 1", len(resp.GetPayments()))
		}
		p := resp.GetPayments()[0]
		if p.GetPaymentId() != "pay-1" || p.GetAccountId() != "acct-1" || p.GetAmountCents() != 3300 ||
			p.GetCurrency() != "BRL" || p.GetStatus() != domain.StatusManualReview || p.GetRiskScore() != 0.55 ||
			!reflect.DeepEqual(p.GetReasons(), []string{"ambiguous"}) || p.GetMerchantCategory() != "gift_cards" ||
			p.GetCreatedAtUnixMs() != created.UnixMilli() {
			t.Fatalf("payment = %#v", p)
		}
	})

	t.Run("repository error returns Internal", func(t *testing.T) {
		srv := newTestServer(&repoStub{recentErr: errors.New("db error")}, &fraudStub{}, &processorStub{})
		_, err := srv.GetRecentPayments(context.Background(), &ledgerv1.GetRecentPaymentsRequest{WorkspaceId: "workspace-1"})
		if status.Code(err) != codes.Internal {
			t.Fatalf("GetRecentPayments() code = %v, want Internal", status.Code(err))
		}
	})
}

func TestStatusToProto(t *testing.T) {
	tests := []struct {
		status string
		want   ledgerv1.PaymentStatus
	}{
		{status: domain.StatusApproved, want: ledgerv1.PaymentStatus_PAYMENT_STATUS_APPROVED},
		{status: domain.StatusDenied, want: ledgerv1.PaymentStatus_PAYMENT_STATUS_DENIED},
		{status: domain.StatusManualReview, want: ledgerv1.PaymentStatus_PAYMENT_STATUS_MANUAL_REVIEW},
		{status: "unknown", want: ledgerv1.PaymentStatus_PAYMENT_STATUS_UNSPECIFIED},
	}

	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			if got := statusToProto(tt.status); got != tt.want {
				t.Errorf("statusToProto(%q) = %v, want %v", tt.status, got, tt.want)
			}
		})
	}
}
