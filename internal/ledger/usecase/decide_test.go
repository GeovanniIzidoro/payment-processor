package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

type decisionRepoStub struct {
	authorizerRepositoryStub

	reviewCase    ReviewCase
	reviewFound   bool
	reviewCaseErr error
	reviewCaseID  string
	reviewCalls   int

	applyCmd     DecisionCommand
	applyApplied bool
	applyErr     error
	applyCalls   int
}

func (r *decisionRepoStub) ReviewCase(_ context.Context, _, paymentID string) (ReviewCase, bool, error) {
	r.reviewCalls++
	r.reviewCaseID = paymentID
	return r.reviewCase, r.reviewFound, r.reviewCaseErr
}

func (r *decisionRepoStub) ApplyDecision(_ context.Context, cmd DecisionCommand) (bool, error) {
	r.applyCalls++
	r.applyCmd = cmd
	return r.applyApplied, r.applyErr
}

func TestDecideReviewValidation(t *testing.T) {
	tests := []struct {
		name     string
		decision string
	}{
		{name: "empty decision", decision: ""},
		{name: "pending decision", decision: "pending"},
		{name: "unknown decision", decision: "escalate"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &decisionRepoStub{}
			processor := &paymentProcessorStub{}
			authorizer := newTestAuthorizer(repo, &fraudScorerStub{}, processor)

			_, err := authorizer.DecideReview(context.Background(), "workspace-1", "pay-1", tt.decision, "alice", "test reason")
			if !errors.Is(err, ErrInvalidDecision) {
				t.Fatalf("DecideReview() error = %v, want %v", err, ErrInvalidDecision)
			}
			if repo.reviewCalls != 0 || processor.calls != 0 || repo.applyCalls != 0 {
				t.Fatalf("unexpected calls: review=%d processor=%d apply=%d", repo.reviewCalls, processor.calls, repo.applyCalls)
			}
		})
	}
}

func TestDecideReviewLookupErrorsAndPreconditions(t *testing.T) {
	loadErr := errors.New("db timeout")
	tests := []struct {
		name      string
		repo      decisionRepoStub
		wantErr   error
		errSubstr string
	}{
		{
			name:      "repository load error",
			repo:      decisionRepoStub{reviewCaseErr: loadErr},
			wantErr:   loadErr,
			errSubstr: "load review",
		},
		{
			name:    "review not found",
			repo:    decisionRepoStub{reviewFound: false},
			wantErr: ErrReviewNotFound,
		},
		{
			name: "review already closed",
			repo: decisionRepoStub{
				reviewFound: true,
				reviewCase:  ReviewCase{PaymentID: "pay-1", ReviewStatus: "closed"},
			},
			wantErr: ErrReviewAlreadyDecided,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := tt.repo
			processor := &paymentProcessorStub{}
			authorizer := newTestAuthorizer(&repo, &fraudScorerStub{}, processor)

			_, err := authorizer.DecideReview(context.Background(), "workspace-1", "pay-1", domain.StatusApproved, "alice", "test reason")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("DecideReview() error = %v, want %v", err, tt.wantErr)
			}
			if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
				t.Fatalf("DecideReview() error = %q, want substring %q", err.Error(), tt.errSubstr)
			}
			if processor.calls != 0 || repo.applyCalls != 0 {
				t.Fatalf("unexpected side effects: processor=%d apply=%d", processor.calls, repo.applyCalls)
			}
		})
	}
}

func TestDecideReviewOutcomes(t *testing.T) {
	baseCase := ReviewCase{
		PaymentID:        "pay-1",
		ReviewStatus:     "resolved",
		Recommendation:   "approve",
		AccountID:        "acct-1",
		CardFingerprint:  "fp-1",
		AmountCents:      1500,
		Currency:         "BRL",
		MerchantCategory: "retail",
		ClientIP:         "127.0.0.1",
	}

	tests := []struct {
		name           string
		recommendation string
		decision       string
		operator       string
		wantOperator   string
		wantFollowed   bool
		wantChargeCall int
		wantEntries    int
	}{
		{
			name:           "approve following recommendation",
			recommendation: "approve",
			decision:       domain.StatusApproved,
			operator:       "alice",
			wantOperator:   "alice",
			wantFollowed:   true,
			wantChargeCall: 1,
			wantEntries:    2,
		},
		{
			name:           "deny overriding approve recommendation with empty operator",
			recommendation: "approve",
			decision:       domain.StatusDenied,
			operator:       "",
			wantOperator:   "unknown",
			wantFollowed:   false,
			wantChargeCall: 0,
			wantEntries:    0,
		},
		{
			name:           "deny following deny recommendation",
			recommendation: "deny",
			decision:       domain.StatusDenied,
			operator:       "bob",
			wantOperator:   "bob",
			wantFollowed:   true,
			wantChargeCall: 0,
			wantEntries:    0,
		},
		{
			name:           "approve when recommendation is escalate_to_human",
			recommendation: "escalate_to_human",
			decision:       domain.StatusApproved,
			operator:       "carol",
			wantOperator:   "carol",
			wantFollowed:   false,
			wantChargeCall: 1,
			wantEntries:    2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rc := baseCase
			rc.Recommendation = tt.recommendation
			repo := &decisionRepoStub{
				reviewFound:  true,
				reviewCase:   rc,
				applyApplied: true,
			}
			processor := &paymentProcessorStub{}
			authorizer := newTestAuthorizer(repo, &fraudScorerStub{}, processor)

			got, err := authorizer.DecideReview(context.Background(), "workspace-1", "pay-1", tt.decision, tt.operator, "test decision reason")
			if err != nil {
				t.Fatalf("DecideReview() error = %v", err)
			}
			if got.PaymentID != "pay-1" || got.Status != tt.decision || got.FollowedRecommendation != tt.wantFollowed {
				t.Fatalf("DecideReview() = %#v, want status=%q followed=%t", got, tt.decision, tt.wantFollowed)
			}
			if processor.calls != tt.wantChargeCall {
				t.Fatalf("processor calls = %d, want %d", processor.calls, tt.wantChargeCall)
			}
			if tt.wantChargeCall == 1 && (processor.payment != "pay-1" || processor.charge.AmountCents != rc.AmountCents || processor.charge.AccountID != rc.AccountID) {
				t.Fatalf("processor received payment=%q charge=%#v", processor.payment, processor.charge)
			}
			if repo.applyCalls != 1 {
				t.Fatalf("apply calls = %d, want 1", repo.applyCalls)
			}
			if repo.applyCmd.Operator != tt.wantOperator || repo.applyCmd.Decision != tt.decision || repo.applyCmd.DecideAt.IsZero() {
				t.Fatalf("apply cmd = %#v, want operator=%q decision=%q", repo.applyCmd, tt.wantOperator, tt.decision)
			}
			if len(repo.applyCmd.Entries) != tt.wantEntries {
				t.Fatalf("apply entries = %d, want %d", len(repo.applyCmd.Entries), tt.wantEntries)
			}
			if tt.wantEntries > 0 && !domain.Balanced(repo.applyCmd.Entries) {
				t.Fatalf("entries are not balanced: %#v", repo.applyCmd.Entries)
			}
		})
	}
}

func TestDecideReviewProcessorAndApplyFailures(t *testing.T) {
	openCase := ReviewCase{
		PaymentID:    "pay-1",
		ReviewStatus: "pending",
		AccountID:    "acct-1",
		AmountCents:  500,
	}

	t.Run("processor error skips ApplyDecision", func(t *testing.T) {
		procErr := errors.New("card declined")
		repo := &decisionRepoStub{reviewFound: true, reviewCase: openCase, applyApplied: true}
		processor := &paymentProcessorStub{err: procErr}
		authorizer := newTestAuthorizer(repo, &fraudScorerStub{}, processor)

		_, err := authorizer.DecideReview(context.Background(), "workspace-1", "pay-1", domain.StatusApproved, "alice", "test decision reason")
		if !errors.Is(err, procErr) || !strings.Contains(err.Error(), "payment processor") {
			t.Fatalf("DecideReview() error = %v, want wrapped processor error", err)
		}
		if repo.applyCalls != 0 {
			t.Fatalf("ApplyDecision called %d times, want 0", repo.applyCalls)
		}
	})

	t.Run("apply error is wrapped", func(t *testing.T) {
		applyErr := errors.New("tx failed")
		repo := &decisionRepoStub{reviewFound: true, reviewCase: openCase, applyErr: applyErr}
		authorizer := newTestAuthorizer(repo, &fraudScorerStub{}, &paymentProcessorStub{})

		_, err := authorizer.DecideReview(context.Background(), "workspace-1", "pay-1", domain.StatusDenied, "alice", "test decision reason")
		if !errors.Is(err, applyErr) || !strings.Contains(err.Error(), "apply decision") {
			t.Fatalf("DecideReview() error = %v, want wrapped apply error", err)
		}
	})

	t.Run("concurrent decision returns ErrReviewAlreadyDecided", func(t *testing.T) {
		repo := &decisionRepoStub{reviewFound: true, reviewCase: openCase, applyApplied: false}
		authorizer := newTestAuthorizer(repo, &fraudScorerStub{}, &paymentProcessorStub{})

		_, err := authorizer.DecideReview(context.Background(), "workspace-1", "pay-1", domain.StatusDenied, "alice", "test decision reason")
		if !errors.Is(err, ErrReviewAlreadyDecided) {
			t.Fatalf("DecideReview() error = %v, want %v", err, ErrReviewAlreadyDecided)
		}
	})
}

func TestRecommendationToStatus(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "approve", want: domain.StatusApproved},
		{input: "deny", want: domain.StatusDenied},
		{input: "escalate_to_human", want: ""},
		{input: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := recommendationToStatus(tt.input); got != tt.want {
				t.Errorf("recommendationToStatus(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
