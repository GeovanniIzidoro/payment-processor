package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

type authorizerRepositoryStub struct {
	lookupResult       domain.Result
	lookupFound        bool
	lookupClash        bool
	lookupErr          error
	lookupKey          string
	requestHash        string
	lookupCalls        int
	accountAccessErr   error
	accountAccessCalls int

	persistedCommand PersistCommand
	persistErr       error
	persistCalls     int

	historyAccountID string
	historyLimit     int
	historyRows      []HistoryEntry
	historyErr       error
	historyCalls     int

	reviewStatus string
	reviewLimit  int
	reviewRows   []ReviewEntry
	reviewErr    error
	reviewCalls  int

	recentLimit int
	recentRows  []PaymentEntry
	recentErr   error
	recentCalls int

	createdAccount        AccountEntry
	createAccountErr      error
	createAccountName     string
	createAccountCurrency string
	createAccountCalls    int

	accountRows   []AccountEntry
	accountsErr   error
	accountsLimit int
	accountsCalls int
}

func (r *authorizerRepositoryStub) FindIdempotencyKey(_ context.Context, _, key, requestHash string) (domain.Result, bool, bool, error) {
	r.lookupCalls++
	r.lookupKey = key
	r.requestHash = requestHash
	return r.lookupResult, r.lookupFound, r.lookupClash, r.lookupErr
}

func (r *authorizerRepositoryStub) EnsureAccountAccess(context.Context, string, string, string) error {
	r.accountAccessCalls++
	return r.accountAccessErr
}

func (r *authorizerRepositoryStub) PersistDecision(_ context.Context, cmd PersistCommand) error {
	r.persistCalls++
	r.persistedCommand = cmd
	return r.persistErr
}

func (r *authorizerRepositoryStub) AccountHistory(_ context.Context, _, accountID string, limit int) ([]HistoryEntry, error) {
	r.historyCalls++
	r.historyAccountID = accountID
	r.historyLimit = limit
	return r.historyRows, r.historyErr
}

func (r *authorizerRepositoryStub) ListReviews(_ context.Context, _, status string, limit int, _ *Cursor) ([]ReviewEntry, error) {
	r.reviewCalls++
	r.reviewStatus = status
	r.reviewLimit = limit
	return r.reviewRows, r.reviewErr
}

func (r *authorizerRepositoryStub) RecentPayments(_ context.Context, _ string, limit int, _ *Cursor) ([]PaymentEntry, error) {
	r.recentCalls++
	r.recentLimit = limit
	return r.recentRows, r.recentErr
}

func (r *authorizerRepositoryStub) CreateAccount(_ context.Context, _, ownerName, currency string) (AccountEntry, error) {
	r.createAccountCalls++
	r.createAccountName = ownerName
	r.createAccountCurrency = currency
	return r.createdAccount, r.createAccountErr
}

func (r *authorizerRepositoryStub) ListAccounts(_ context.Context, _ string, limit int, _ *Cursor) ([]AccountEntry, error) {
	r.accountsCalls++
	r.accountsLimit = limit
	return r.accountRows, r.accountsErr
}

func (r *authorizerRepositoryStub) ReviewCase(_ context.Context, _, _ string) (ReviewCase, bool, error) {
	return ReviewCase{}, false, nil
}

func (r *authorizerRepositoryStub) ApplyDecision(_ context.Context, _ DecisionCommand) (bool, error) {
	return false, nil
}

type fraudScorerStub struct {
	decision domain.Decision
	err      error
	calls    int
	payment  string
	charge   domain.Charge
	ctx      context.Context
}

func (f *fraudScorerStub) Score(ctx context.Context, paymentID string, charge domain.Charge) (domain.Decision, error) {
	f.calls++
	f.payment = paymentID
	f.charge = charge
	f.ctx = ctx
	return f.decision, f.err
}

type paymentProcessorStub struct {
	err     error
	calls   int
	payment string
	charge  domain.Charge
}

func (p *paymentProcessorStub) Charge(_ context.Context, paymentID string, charge domain.Charge) (ProcessorResult, error) {
	p.calls++
	p.payment = paymentID
	p.charge = charge
	return ProcessorResult{Reference: "pi_test", Status: "succeeded"}, p.err
}

func newTestAuthorizer(repo Repository, fraud FraudScorer, processor PaymentProcessor) *Authorizer {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewAuthorizer(repo, fraud, processor, logger)
}

func TestClampLimit(t *testing.T) {
	tests := []struct {
		name  string
		input int
		want  int
	}{
		{name: "negative limit uses default", input: -1, want: 20},
		{name: "zero limit uses default", input: 0, want: 20},
		{name: "minimum positive limit is preserved", input: 1, want: 1},
		{name: "maximum allowed limit is preserved", input: 100, want: 100},
		{name: "limit above maximum uses default", input: 101, want: 20},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clampLimit(tt.input); got != tt.want {
				t.Errorf("clampLimit(%d) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

func TestAuthorizerHistory(t *testing.T) {
	repoErr := errors.New("repository failure")
	repo := &authorizerRepositoryStub{
		historyRows: []HistoryEntry{{PaymentID: "payment-123"}},
		historyErr:  repoErr,
	}
	authorizer := &Authorizer{repo: repo}

	got, err := authorizer.History(context.Background(), "workspace-1", "account-123", 0)
	if !errors.Is(err, repoErr) {
		t.Fatalf("History() error = %v, want %v", err, repoErr)
	}
	if len(got) != 1 || got[0].PaymentID != "payment-123" {
		t.Errorf("History() = %#v, want repository rows", got)
	}
	if repo.historyCalls != 1 || repo.historyAccountID != "account-123" || repo.historyLimit != 20 {
		t.Errorf("AccountHistory() called %d times with account %q and limit %d", repo.historyCalls, repo.historyAccountID, repo.historyLimit)
	}
}

func TestAuthorizerReviews(t *testing.T) {
	statuses := []string{"", "pending", "investigating", "resolved", "closed"}
	for _, status := range statuses {
		t.Run("allows status "+status, func(t *testing.T) {
			repo := &authorizerRepositoryStub{
				reviewRows: []ReviewEntry{{PaymentID: "payment-123"}},
			}
			authorizer := &Authorizer{repo: repo}

			got, _, err := authorizer.Reviews(context.Background(), "workspace-1", status, 100, "")
			if err != nil {
				t.Fatalf("Reviews() error = %v, want nil", err)
			}
			if len(got) != 1 || got[0].PaymentID != "payment-123" {
				t.Errorf("Reviews() = %#v, want repository rows", got)
			}
			if repo.reviewCalls != 1 || repo.reviewStatus != status || repo.reviewLimit != 101 {
				t.Errorf("ListReviews() called %d times with status %q and limit %d", repo.reviewCalls, repo.reviewStatus, repo.reviewLimit)
			}
		})
	}
}

func TestAuthorizerReviewsRejectsUnknownStatus(t *testing.T) {
	repo := &authorizerRepositoryStub{}
	authorizer := &Authorizer{repo: repo}

	got, _, err := authorizer.Reviews(context.Background(), "workspace-1", "unknown", 10, "")
	if err == nil || err.Error() != `ledger: unknown review status "unknown"` {
		t.Fatalf("Reviews() error = %v, want unknown review status error", err)
	}
	if got != nil {
		t.Errorf("Reviews() = %#v, want nil for invalid status", got)
	}
	if repo.reviewCalls != 0 {
		t.Errorf("ListReviews() called %d times, want 0 for invalid status", repo.reviewCalls)
	}
}

func TestAuthorizerRecent(t *testing.T) {
	repoErr := errors.New("repository failure")
	repo := &authorizerRepositoryStub{
		recentRows: []PaymentEntry{{PaymentID: "payment-123"}},
		recentErr:  repoErr,
	}
	authorizer := &Authorizer{repo: repo}

	got, _, err := authorizer.Recent(context.Background(), "workspace-1", 101, "")
	if !errors.Is(err, repoErr) {
		t.Fatalf("Recent() error = %v, want %v", err, repoErr)
	}
	if got != nil {
		t.Errorf("Recent() = %#v, want no page on repository error", got)
	}
	if repo.recentCalls != 1 || repo.recentLimit != 21 {
		t.Errorf("RecentPayments() called %d times with limit %d", repo.recentCalls, repo.recentLimit)
	}
}

func TestAuthorizeRejectsInvalidCharge(t *testing.T) {
	tests := []struct {
		name    string
		charge  domain.Charge
		wantErr error
	}{
		{
			name:    "missing idempotency key",
			charge:  domain.Charge{AccountID: "account-123", AmountCents: 500},
			wantErr: domain.ErrMissingIdempotencyKey,
		},
		{
			name:    "missing account",
			charge:  domain.Charge{IdempotencyKey: "request-123", AmountCents: 500},
			wantErr: domain.ErrMissingAccount,
		},
		{
			name:    "non-positive amount",
			charge:  domain.Charge{IdempotencyKey: "request-123", AccountID: "account-123"},
			wantErr: domain.ErrInvalidAmount,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &authorizerRepositoryStub{}
			fraud := &fraudScorerStub{}
			processor := &paymentProcessorStub{}
			authorizer := newTestAuthorizer(repo, fraud, processor)

			_, err := authorizer.Authorize(context.Background(), tt.charge)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Authorize() error = %v, want %v", err, tt.wantErr)
			}
			if repo.lookupCalls != 0 || fraud.calls != 0 || processor.calls != 0 {
				t.Errorf("invalid charge reached downstream dependencies: lookup=%d fraud=%d processor=%d", repo.lookupCalls, fraud.calls, processor.calls)
			}
		})
	}
}

func TestAuthorizeLookupErrorsAndConflicts(t *testing.T) {
	repoFailure := errors.New("lookup failed")
	tests := []struct {
		name    string
		repo    authorizerRepositoryStub
		wantErr error
	}{
		{
			name:    "repository failure",
			repo:    authorizerRepositoryStub{lookupErr: repoFailure},
			wantErr: repoFailure,
		},
		{
			name:    "idempotency conflict",
			repo:    authorizerRepositoryStub{lookupClash: true},
			wantErr: domain.ErrIdempotencyConflict,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := tt.repo
			fraud := &fraudScorerStub{}
			processor := &paymentProcessorStub{}
			authorizer := newTestAuthorizer(&repo, fraud, processor)

			_, err := authorizer.Authorize(context.Background(), validCharge())
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Authorize() error = %v, want %v", err, tt.wantErr)
			}
			if repo.lookupCalls != 1 || fraud.calls != 0 || processor.calls != 0 || repo.persistCalls != 0 {
				t.Errorf("unexpected calls: lookup=%d fraud=%d processor=%d persist=%d", repo.lookupCalls, fraud.calls, processor.calls, repo.persistCalls)
			}
		})
	}
}

func TestAuthorizeReturnsReplay(t *testing.T) {
	repo := &authorizerRepositoryStub{
		lookupResult: domain.Result{
			PaymentID: "payment-existing",
			Decision:  domain.Decision{Status: domain.StatusApproved},
		},
		lookupFound: true,
	}
	fraud := &fraudScorerStub{}
	processor := &paymentProcessorStub{}
	authorizer := newTestAuthorizer(repo, fraud, processor)

	got, err := authorizer.Authorize(context.Background(), validCharge())
	if err != nil {
		t.Fatalf("Authorize() error = %v, want nil", err)
	}
	if got.PaymentID != "payment-existing" || got.Decision.Status != domain.StatusApproved || !got.Replayed {
		t.Errorf("Authorize() = %#v, want replayed stored result", got)
	}
	if fraud.calls != 0 || processor.calls != 0 || repo.persistCalls != 0 {
		t.Errorf("replay triggered side effects: fraud=%d processor=%d persist=%d", fraud.calls, processor.calls, repo.persistCalls)
	}
}

func TestAuthorizeRejectsForeignWorkspaceAccountBeforeCharging(t *testing.T) {
	repo := &authorizerRepositoryStub{accountAccessErr: domain.ErrAccountWorkspaceMismatch}
	fraud := &fraudScorerStub{decision: domain.Decision{Status: domain.StatusApproved}}
	processor := &paymentProcessorStub{}
	authorizer := newTestAuthorizer(repo, fraud, processor)

	_, err := authorizer.Authorize(context.Background(), validCharge())
	if !errors.Is(err, domain.ErrAccountWorkspaceMismatch) {
		t.Fatalf("Authorize() error = %v, want foreign workspace rejection", err)
	}
	if fraud.calls != 0 || processor.calls != 0 || repo.persistCalls != 0 {
		t.Fatalf("cross-workspace request caused side effects: fraud=%d processor=%d persist=%d", fraud.calls, processor.calls, repo.persistCalls)
	}
}

func TestAuthorizeApprovedPayment(t *testing.T) {
	charge := validCharge()
	repo := &authorizerRepositoryStub{}
	fraud := &fraudScorerStub{
		decision: domain.Decision{Status: domain.StatusApproved, RiskScore: 0.1},
	}
	processor := &paymentProcessorStub{}
	authorizer := newTestAuthorizer(repo, fraud, processor)

	got, err := authorizer.Authorize(context.Background(), charge)
	if err != nil {
		t.Fatalf("Authorize() error = %v, want nil", err)
	}
	if got.PaymentID == "" || got.Decision.Status != domain.StatusApproved || got.Decision.RiskScore != 0.1 {
		t.Errorf("Authorize() = %#v, want a generated payment ID and approved decision", got)
	}
	if fraud.calls != 1 || processor.calls != 1 || repo.persistCalls != 1 {
		t.Fatalf("calls: fraud=%d processor=%d persist=%d, want one each", fraud.calls, processor.calls, repo.persistCalls)
	}
	if fraud.payment != got.PaymentID || processor.payment != got.PaymentID || repo.persistedCommand.PaymentID != got.PaymentID {
		t.Errorf("payment IDs differ across fraud, processor, persistence, and result")
	}
	if fraud.charge.OccurredAt.IsZero() || processor.charge.OccurredAt.IsZero() || repo.persistedCommand.Charge.OccurredAt.IsZero() {
		t.Errorf("Authorize() did not populate OccurredAt before downstream calls")
	}
	if _, ok := fraud.ctx.Deadline(); !ok {
		t.Errorf("fraud scorer context has no timeout deadline")
	}
	if len(repo.persistedCommand.Entries) != 2 || !domain.Balanced(repo.persistedCommand.Entries) {
		t.Errorf("persisted entries = %#v, want balanced debit and credit", repo.persistedCommand.Entries)
	}
	expectedHash := sha256.Sum256(fmt.Appendf(nil,
		"%s|%s|%s|%d|%s",
		charge.WorkspaceID,
		charge.AccountID,
		charge.CardFingerprint,
		charge.AmountCents,
		charge.Currency,
	))
	if repo.persistedCommand.RequestHash != hex.EncodeToString(expectedHash[:]) {
		t.Errorf("request hash = %q, want hash of charge identity fields", repo.persistedCommand.RequestHash)
	}
}

func TestAuthorizePaymentIDIsStableAcrossRetry(t *testing.T) {
	repo := &authorizerRepositoryStub{}
	fraud := &fraudScorerStub{decision: domain.Decision{Status: domain.StatusApproved}}
	processor := &paymentProcessorStub{}
	authorizer := newTestAuthorizer(repo, fraud, processor)
	charge := validCharge()
	first, err := authorizer.Authorize(context.Background(), charge)
	if err != nil {
		t.Fatal(err)
	}
	second, err := authorizer.Authorize(context.Background(), charge)
	if err != nil {
		t.Fatal(err)
	}
	if first.PaymentID == "" || second.PaymentID != first.PaymentID {
		t.Fatalf("retry payment IDs = %q and %q; want stable identity", first.PaymentID, second.PaymentID)
	}
	if processor.calls != 2 || processor.payment != first.PaymentID {
		t.Fatalf("processor calls=%d payment=%q", processor.calls, processor.payment)
	}
}

func TestAuthorizeDoesNotChargeNonApprovedPayments(t *testing.T) {
	tests := []struct {
		name   string
		status string
	}{
		{name: "denied", status: domain.StatusDenied},
		{name: "manual review", status: domain.StatusManualReview},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &authorizerRepositoryStub{}
			fraud := &fraudScorerStub{decision: domain.Decision{Status: tt.status}}
			processor := &paymentProcessorStub{}
			authorizer := newTestAuthorizer(repo, fraud, processor)

			got, err := authorizer.Authorize(context.Background(), validCharge())
			if err != nil {
				t.Fatalf("Authorize() error = %v, want nil", err)
			}
			if got.Decision.Status != tt.status {
				t.Errorf("decision status = %q, want %q", got.Decision.Status, tt.status)
			}
			if processor.calls != 0 {
				t.Errorf("PaymentProcessor.Charge() called %d times, want 0", processor.calls)
			}
			if repo.persistCalls != 1 || len(repo.persistedCommand.Entries) != 0 {
				t.Errorf("persisted command = %#v, want one decision without ledger entries", repo.persistedCommand)
			}
		})
	}
}

func TestAuthorizeFraudFailureRoutesToManualReview(t *testing.T) {
	repo := &authorizerRepositoryStub{}
	fraud := &fraudScorerStub{err: errors.New("fraud service unavailable")}
	processor := &paymentProcessorStub{}
	authorizer := newTestAuthorizer(repo, fraud, processor)

	got, err := authorizer.Authorize(context.Background(), validCharge())
	if err != nil {
		t.Fatalf("Authorize() error = %v, want nil", err)
	}
	if got.Decision.Status != domain.StatusManualReview || !got.Decision.Degraded {
		t.Errorf("decision = %#v, want degraded manual review", got.Decision)
	}
	if len(got.Decision.Reasons) != 1 || got.Decision.Reasons[0] != "fraud_service_unavailable" {
		t.Errorf("decision reasons = %#v, want fraud service unavailable reason", got.Decision.Reasons)
	}
	if processor.calls != 0 || repo.persistCalls != 1 {
		t.Errorf("calls: processor=%d persist=%d, want 0 and 1", processor.calls, repo.persistCalls)
	}
}

func TestAuthorizeProcessorFailureIsWrapped(t *testing.T) {
	processorFailure := errors.New("processor rejected request")
	repo := &authorizerRepositoryStub{}
	fraud := &fraudScorerStub{decision: domain.Decision{Status: domain.StatusApproved}}
	processor := &paymentProcessorStub{err: processorFailure}
	authorizer := newTestAuthorizer(repo, fraud, processor)

	_, err := authorizer.Authorize(context.Background(), validCharge())
	if !errors.Is(err, processorFailure) {
		t.Fatalf("Authorize() error = %v, want wrapped processor error", err)
	}
	if err.Error() != "payment processor: processor rejected request" {
		t.Errorf("Authorize() error = %q, want contextual error", err)
	}
	if repo.persistCalls != 0 {
		t.Errorf("PersistDecision() called %d times after processor failure, want 0", repo.persistCalls)
	}
}

func TestAuthorizePersistenceFailureIsWrapped(t *testing.T) {
	persistFailure := errors.New("database unavailable")
	repo := &authorizerRepositoryStub{persistErr: persistFailure}
	fraud := &fraudScorerStub{decision: domain.Decision{Status: domain.StatusDenied}}
	authorizer := newTestAuthorizer(repo, fraud, &paymentProcessorStub{})

	_, err := authorizer.Authorize(context.Background(), validCharge())
	if !errors.Is(err, persistFailure) {
		t.Fatalf("Authorize() error = %v, want wrapped persistence error", err)
	}
	if err.Error() != "persist decision: database unavailable" {
		t.Errorf("Authorize() error = %q, want contextual error", err)
	}
}

func TestHashCharge(t *testing.T) {
	charge := validCharge()
	want := sha256.Sum256(fmt.Appendf(nil,
		"%s|%s|%s|%d|%s",
		charge.WorkspaceID,
		charge.AccountID,
		charge.CardFingerprint,
		charge.AmountCents,
		charge.Currency,
	))

	if got := hashCharge(charge); got != hex.EncodeToString(want[:]) {
		t.Errorf("hashCharge() = %q, want SHA-256 of charge identity fields", got)
	}
}

func validCharge() domain.Charge {
	return domain.Charge{
		WorkspaceID:     "workspace-1",
		IdempotencyKey:  "request-123",
		AccountID:       "account-123",
		CardFingerprint: "card-fingerprint",
		AmountCents:     500,
		Currency:        "USD",
	}
}
