package adapter

import (
	"context"
	"errors"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	authorizer *usecase.Authorizer
}

func (s Server) Authorize(ctx context.Context, req *ledgerv1.AuthorizeRequest) (*ledgerv1.AuthorizeResponse, error) {
	start := time.Now()
	_ = start // TODO: observe latency when the metrics are wired

	charge := domain.Charge{
		WorkspaceID:      req.GetWorkspaceId(),
		IdempotencyKey:   req.GetIdempotencyKey(),
		AccountID:        req.GetAccountId(),
		CardFingerprint:  req.GetCardFingerprint(),
		AmountCents:      req.GetAmountCents(),
		Currency:         req.GetCurrency(),
		ClientIP:         req.GetClientIp(),
		MerchantCategory: req.GetMerchantCategory(),
	}

	result, err := s.authorizer.Authorize(ctx, charge)
	if err != nil {
		return nil, mapError(err)
	}

	authorizeDuration.WithLabelValues().Observe(time.Since(start).Seconds())
	countDecision(result.Decision.Status, result.Replayed, charge.AmountCents)

	return &ledgerv1.AuthorizeResponse{
		PaymentId: result.PaymentID,
		Status:    statusToProto(result.Decision.Status),
		RiskScore: result.Decision.RiskScore,
		Reasons:   result.Decision.Reasons,
		Replayed:  result.Replayed,
	}, nil
}

func (s Server) CreateAccount(ctx context.Context, req *ledgerv1.CreateAccountRequest) (*ledgerv1.Account, error) {
	account, err := s.authorizer.CreateAccount(ctx, req.GetWorkspaceId(), req.GetOwnerName(), req.GetCurrency())
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidAccountName), errors.Is(err, domain.ErrInvalidCurrency), errors.Is(err, domain.ErrMissingWorkspace):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		default:
			return nil, status.Error(codes.Internal, "account creation failed")
		}
	}
	return &ledgerv1.Account{
		AccountId:       account.AccountID,
		OwnerName:       account.OwnerName,
		Currency:        account.Currency,
		CreatedAtUnixMs: account.CreatedAt.UnixMilli(),
	}, nil
}

func (s Server) ListAccounts(ctx context.Context, req *ledgerv1.ListAccountsRequest) (*ledgerv1.ListAccountsResponse, error) {
	accounts, nextCursor, err := s.authorizer.Accounts(ctx, req.GetWorkspaceId(), int(req.GetLimit()), req.GetCursor())
	if err != nil {
		if errors.Is(err, usecase.ErrInvalidCursor) {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Internal, "account lookup failed")
	}
	out := make([]*ledgerv1.Account, 0, len(accounts))
	for _, account := range accounts {
		out = append(out, &ledgerv1.Account{
			AccountId:       account.AccountID,
			OwnerName:       account.OwnerName,
			Currency:        account.Currency,
			CreatedAtUnixMs: account.CreatedAt.UnixMilli(),
		})
	}
	return &ledgerv1.ListAccountsResponse{Accounts: out, NextCursor: nextCursor}, nil
}

func (s Server) GetAccountHistory(ctx context.Context, req *ledgerv1.GetAccountHistoryRequest) (*ledgerv1.GetAccountHistoryResponse, error) {
	entries, err := s.authorizer.History(ctx, req.GetWorkspaceId(), req.GetAccountId(), int(req.GetLimit()))
	if err != nil {
		return nil, status.Error(codes.Internal, "history lookup failed")
	}

	out := make([]*ledgerv1.HistoryEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, &ledgerv1.HistoryEntry{
			PaymentId:        e.PaymentID,
			AmountCents:      e.AmountCents,
			Currency:         e.Currency,
			Status:           e.Status,
			MerchantCategory: e.MerchantCategory,
			ClientIp:         e.ClientIP,
			OccurredAtUnixMs: e.OccurredAt.UnixMilli(),
		})
	}

	return &ledgerv1.GetAccountHistoryResponse{Entries: out}, nil
}

func (s Server) ListReviews(ctx context.Context, req *ledgerv1.ListReviewsRequest) (*ledgerv1.ListReviewsResponse, error) {
	reviews, nextCursor, err := s.authorizer.Reviews(ctx, req.GetWorkspaceId(), req.GetStatus(), int(req.GetLimit()), req.GetCursor())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	out := make([]*ledgerv1.Review, 0, len(reviews))
	for _, r := range reviews {
		out = append(out, &ledgerv1.Review{
			PaymentId:        r.PaymentID,
			AccountId:        r.AccountID,
			AccountName:      r.AccountName,
			Status:           r.Status,
			Report:           r.Report,
			ReportPtBr:       r.ReportPTBR,
			Recommendation:   r.Recommendation,
			Decision:         r.Decision,
			DecidedBy:        r.DecideBy,
			DecisionReason:   r.DecisionReason,
			AmountCents:      r.AmountCents,
			Currency:         r.Currency,
			MerchantCategory: r.MerchantCategory,
			RiskScore:        r.RiskScore,
			CreatedAtUnixMs:  r.CreatedAt.UnixMilli(),
			UpdatedAtUnixMs:  r.UpdatedAt.UnixMilli(),
		})
		for _, history := range r.DecisionHistory {
			out[len(out)-1].DecisionHistory = append(out[len(out)-1].DecisionHistory, &ledgerv1.ReviewDecisionHistory{
				Decision: history.Decision, Operator: history.Operator, Reason: history.Reason,
				CreatedAtUnixMs: history.CreatedAt.UnixMilli(),
			})
		}
	}

	return &ledgerv1.ListReviewsResponse{Reviews: out, NextCursor: nextCursor}, nil
}

func (s Server) DecideReview(ctx context.Context, req *ledgerv1.DecideReviewRequest) (*ledgerv1.DecideReviewResponse, error) {
	result, err := s.authorizer.DecideReview(ctx,
		req.GetWorkspaceId(), req.GetPaymentId(), req.GetDecision(), req.GetOperator(), req.GetReason())
	if err != nil {
		switch {
		case errors.Is(err, usecase.ErrInvalidDecision):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, usecase.ErrInvalidDecisionReason):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, usecase.ErrReviewNotFound):
			return nil, status.Error(codes.NotFound, err.Error())
		case errors.Is(err, usecase.ErrReviewAlreadyDecided):
			return nil, status.Error(codes.AlreadyExists, err.Error())
		default:
			return nil, status.Error(codes.Internal, "decision failed")
		}
	}

	countReviewDecision(result.Status, result.FollowedRecommendation)

	return &ledgerv1.DecideReviewResponse{
		PaymentId:              result.PaymentID,
		Status:                 result.Status,
		FollowedRecommendation: result.FollowedRecommendation,
	}, nil
}

func (s Server) GetRecentPayments(ctx context.Context, req *ledgerv1.GetRecentPaymentsRequest) (*ledgerv1.GetRecentPaymentsResponse, error) {
	payments, nextCursor, err := s.authorizer.Recent(ctx, req.GetWorkspaceId(), int(req.GetLimit()), req.GetCursor())
	if err != nil {
		if errors.Is(err, usecase.ErrInvalidCursor) {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Internal, "recent payments lookup failed")
	}

	out := make([]*ledgerv1.RecentPayment, 0, len(payments))
	for _, p := range payments {
		out = append(out, &ledgerv1.RecentPayment{
			PaymentId:        p.PaymentID,
			AccountId:        p.AccountID,
			AmountCents:      p.AmountCents,
			Currency:         p.Currency,
			Status:           p.Status,
			RiskScore:        p.RiskScore,
			Reasons:          p.Reasons,
			MerchantCategory: p.MerchantCategory,
			CreatedAtUnixMs:  p.CreatedAt.UnixMilli(),
		})
	}

	return &ledgerv1.GetRecentPaymentsResponse{Payments: out, NextCursor: nextCursor}, nil
}

func NewServer(authorizer *usecase.Authorizer) *Server {
	return &Server{authorizer: authorizer}
}

func statusToProto(s string) ledgerv1.PaymentStatus {
	switch s {
	case domain.StatusApproved:
		return ledgerv1.PaymentStatus_PAYMENT_STATUS_APPROVED
	case domain.StatusDenied:
		return ledgerv1.PaymentStatus_PAYMENT_STATUS_DENIED
	case domain.StatusManualReview:
		return ledgerv1.PaymentStatus_PAYMENT_STATUS_MANUAL_REVIEW
	default:
		return ledgerv1.PaymentStatus_PAYMENT_STATUS_UNSPECIFIED
	}
}

func mapError(err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidAmount),
		errors.Is(err, domain.ErrMissingWorkspace),
		errors.Is(err, domain.ErrMissingAccount),
		errors.Is(err, domain.ErrMissingIdempotencyKey),
		errors.Is(err, domain.ErrInvalidAccountID),
		errors.Is(err, domain.ErrInvalidCurrency):
		return status.Error(codes.InvalidArgument, err.Error())

	case errors.Is(err, domain.ErrAccountWorkspaceMismatch):
		return status.Error(codes.NotFound, "account not found")

	case errors.Is(err, domain.ErrIdempotencyConflict):
		return status.Error(codes.AlreadyExists, err.Error())

	default:
		return status.Error(codes.Internal, "authorization failed")
	}
}
