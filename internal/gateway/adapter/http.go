// Package adapter implements the public HTTP edge: payment intake,
// review streaming over SSE and operational endpoints.
package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/infra"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	// bufferPool recycles response buffers. Encoding into a pooled buffer
	// then writing once avoids a heap allocation per request on the hot
	// path, which keeps GC pressure flat under load.
	bufferPool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, 4*1024)
			return &b
		},
	}

	sseHeartbeatInterval = 15 * time.Second
)

// EventStreamer delivers live events: per payment for case detail
// screens and globally for the live feed.
type EventStreamer interface {
	Subscribe(workspaceID, paymentID string) (ch <-chan []byte, cancel func())
	SubscribeAll(workspaceID string) (ch <-chan infra.Event, cancel func())
}

// Handler exposes the HTTP API.
type Handler struct {
	ledger  ledgerv1.LedgerServiceClient
	streams EventStreamer
	logger  *slog.Logger
	limiter *rateLimiter
	timeout time.Duration
}

// NewHandler wires the edge.
func NewHandler(ledger ledgerv1.LedgerServiceClient, streams EventStreamer, logger *slog.Logger) *Handler {
	return &Handler{
		ledger:  ledger,
		streams: streams,
		logger:  logger,
		limiter: newRateLimiter(50, time.Second),
		timeout: 5 * time.Second,
	}
}

// Routes builds the mux.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/payments",
		instrumented("/v1/payments", h.rateLimited(h.createPayment)))
	mux.HandleFunc("GET /v1/accounts",
		instrumented("/v1/accounts", h.listAccounts))
	mux.HandleFunc("POST /v1/accounts",
		instrumented("/v1/accounts", h.createAccount))
	mux.HandleFunc("GET /v1/accounts/{account_id}/history",
		instrumented("/v1/accounts/history", h.accountHistory))
	mux.HandleFunc("GET /v1/payments/recent",
		instrumented("/v1/payments/recent", h.recentPayments))
	mux.HandleFunc("GET /v1/reviews",
		instrumented("/v1/reviews", h.listReviews))
	mux.HandleFunc("POST /v1/reviews/{payment_id}/decision",
		instrumented("/v1/reviews/decision", h.decideReview))
	mux.HandleFunc("GET /v1/reviews/{payment_id}/stream", trackSSE(h.streamReview))
	mux.HandleFunc("GET /v1/events/stream", trackSSE(h.streamAll))
	mux.Handle("GET /metrics", metricsHandler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

type paymentRequest struct {
	AccountID        string `json:"account_id"`
	CardFingerprint  string `json:"card_fingerprint"`
	AmountCents      int64  `json:"amount_cents"`
	Currency         string `json:"currency"`
	MerchantCategory string `json:"merchant_category"`
}

type paymentResponse struct {
	PaymentID string   `json:"payment_id"`
	Status    string   `json:"status"`
	RiskScore float64  `json:"risk_score"`
	Reasons   []string `json:"reasons"`
	Replayed  bool     `json:"replayed"`
}

type accountResponse struct {
	AccountID       string `json:"account_id"`
	OwnerName       string `json:"owner_name"`
	Currency        string `json:"currency"`
	CreatedAtUnixMs int64  `json:"created_at_unix_ms"`
}

func accountPayload(account *ledgerv1.Account) accountResponse {
	return accountResponse{
		AccountID:       account.GetAccountId(),
		OwnerName:       account.GetOwnerName(),
		Currency:        account.GetCurrency(),
		CreatedAtUnixMs: account.GetCreatedAtUnixMs(),
	}
}

func reviewHistoryPayload(items []*ledgerv1.ReviewDecisionHistory) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{
			"decision":           item.GetDecision(),
			"operator":           item.GetOperator(),
			"reason":             item.GetReason(),
			"created_at_unix_ms": item.GetCreatedAtUnixMs(),
		})
	}
	return out
}

func (h *Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	resp, err := h.ledger.ListAccounts(ctx, &ledgerv1.ListAccountsRequest{Limit: queryLimit(r), WorkspaceId: authenticatedWorkspace(r.Context()), Cursor: r.URL.Query().Get("cursor")}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}
	accounts := make([]accountResponse, 0, len(resp.GetAccounts()))
	for _, account := range resp.GetAccounts() {
		accounts = append(accounts, accountPayload(account))
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts, "next_cursor": resp.GetNextCursor()})
}

func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var request struct {
		OwnerName string `json:"owner_name"`
		Currency  string `json:"currency"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&request); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	account, err := h.ledger.CreateAccount(ctx, &ledgerv1.CreateAccountRequest{
		OwnerName:   request.OwnerName,
		Currency:    request.Currency,
		WorkspaceId: authenticatedWorkspace(r.Context()),
	}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}
	h.writeJSON(w, http.StatusCreated, accountPayload(account))
}

func (h *Handler) accountHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	resp, err := h.ledger.GetAccountHistory(ctx, &ledgerv1.GetAccountHistoryRequest{
		AccountId:   r.PathValue("account_id"),
		Limit:       queryLimit(r),
		WorkspaceId: authenticatedWorkspace(r.Context()),
	}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}
	type historyEntry struct {
		PaymentID        string `json:"payment_id"`
		AmountCents      int64  `json:"amount_cents"`
		Currency         string `json:"currency"`
		Status           string `json:"status"`
		MerchantCategory string `json:"merchant_category"`
		ClientIP         string `json:"client_ip"`
		OccurredAtUnixMs int64  `json:"occurred_at_unix_ms"`
	}
	entries := make([]historyEntry, 0, len(resp.GetEntries()))
	for _, entry := range resp.GetEntries() {
		entries = append(entries, historyEntry{PaymentID: entry.GetPaymentId(), AmountCents: entry.GetAmountCents(), Currency: entry.GetCurrency(), Status: entry.GetStatus(), MerchantCategory: entry.GetMerchantCategory(), ClientIP: entry.GetClientIp(), OccurredAtUnixMs: entry.GetOccurredAtUnixMs()})
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (h *Handler) createPayment(w http.ResponseWriter, r *http.Request) {
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		h.writeError(w, http.StatusBadRequest, "Idempotency-Key header is required")
		return
	}

	var req paymentRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	resp, err := h.ledger.Authorize(ctx, &ledgerv1.AuthorizeRequest{
		IdempotencyKey:   idempotencyKey,
		AccountId:        req.AccountID,
		CardFingerprint:  req.CardFingerprint,
		AmountCents:      req.AmountCents,
		Currency:         req.Currency,
		ClientIp:         clientIP(r),
		MerchantCategory: req.MerchantCategory,
		WorkspaceId:      authenticatedWorkspace(r.Context()),
	}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}

	h.writeJSON(w, http.StatusCreated, paymentResponse{
		PaymentID: resp.GetPaymentId(),
		Status:    statusLabel(resp.GetStatus()),
		RiskScore: resp.GetRiskScore(),
		Reasons:   resp.GetReasons(),
		Replayed:  resp.GetReplayed(),
	})
}

// streamReview pushes investigation progress as Server-Sent Events.
func (h *Handler) streamReview(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("payment_id")
	if paymentID == "" {
		h.writeError(w, http.StatusBadRequest, "payment id is required")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		h.writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	// The opening comment pushes bytes through buffering proxies so
	// EventSource fires onopen immediately instead of on first event.
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	events, cancel := h.streams.Subscribe(authenticatedWorkspace(r.Context()), paymentID)
	defer cancel()

	heartbeat := time.NewTicker(sseHeartbeatInterval)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case payload, open := <-events:
			if !open {
				return
			}
			if _, err := fmt.Fprintf(w, "event: progress\ndata: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// streamAll pushes every payment and review event over one SSE
// connection. It is the feed behind the operator console home.
func (h *Handler) streamAll(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		h.writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	// The opening comment pushes bytes through buffering proxies so
	// EventSource fires onopen immediately instead of on first event.
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	events, cancel := h.streams.SubscribeAll(authenticatedWorkspace(r.Context()))
	defer cancel()

	heartbeat := time.NewTicker(sseHeartbeatInterval)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev, open := <-events:
			if !open {
				return
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Kind, ev.Payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// listReviews returns the review queue for the console.
func (h *Handler) listReviews(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	resp, err := h.ledger.ListReviews(ctx, &ledgerv1.ListReviewsRequest{
		Status:      r.URL.Query().Get("status"),
		Limit:       queryLimit(r),
		WorkspaceId: authenticatedWorkspace(r.Context()),
		Cursor:      r.URL.Query().Get("cursor"),
	}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}

	type review struct {
		PaymentID        string  `json:"payment_id"`
		AccountID        string  `json:"account_id"`
		AccountName      string  `json:"account_name"`
		Status           string  `json:"status"`
		Report           string  `json:"report"`
		ReportPtBr       string  `json:"report_pt_br"`
		Recommendation   string  `json:"recommendation"`
		Decision         string  `json:"decision"`
		DecidedBy        string  `json:"decided_by"`
		DecisionReason   string  `json:"decision_reason"`
		DecisionHistory  []any   `json:"decision_history"`
		AmountCents      int64   `json:"amount_cents"`
		Currency         string  `json:"currency"`
		MerchantCategory string  `json:"merchant_category"`
		RiskScore        float64 `json:"risk_score"`
		CreatedAtUnixMs  int64   `json:"created_at_unix_ms"`
		UpdatedAtUnixMs  int64   `json:"updated_at_unix_ms"`
	}
	out := make([]review, 0, len(resp.GetReviews()))
	for _, rv := range resp.GetReviews() {
		out = append(out, review{
			PaymentID:        rv.GetPaymentId(),
			AccountID:        rv.GetAccountId(),
			AccountName:      rv.GetAccountName(),
			Status:           rv.GetStatus(),
			Report:           rv.GetReport(),
			ReportPtBr:       rv.GetReportPtBr(),
			Recommendation:   rv.GetRecommendation(),
			Decision:         rv.GetDecision(),
			DecidedBy:        rv.GetDecidedBy(),
			DecisionReason:   rv.GetDecisionReason(),
			DecisionHistory:  reviewHistoryPayload(rv.GetDecisionHistory()),
			AmountCents:      rv.GetAmountCents(),
			Currency:         rv.GetCurrency(),
			MerchantCategory: rv.GetMerchantCategory(),
			RiskScore:        rv.GetRiskScore(),
			CreatedAtUnixMs:  rv.GetCreatedAtUnixMs(),
			UpdatedAtUnixMs:  rv.GetUpdatedAtUnixMs(),
		})
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"reviews": out, "next_cursor": resp.GetNextCursor()})
}

// decideReview applies the human decision to one review case.
func (h *Handler) decideReview(w http.ResponseWriter, r *http.Request) {
	paymentID := r.PathValue("payment_id")
	if paymentID == "" {
		h.writeError(w, http.StatusBadRequest, "payment id is required")
		return
	}

	var req struct {
		Decision string `json:"decision"`
		Operator string `json:"operator"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if user, ok := authenticatedUser(r.Context()); ok {
		req.Operator = user.FirstName + " " + user.LastName
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" || len([]rune(req.Reason)) > 500 {
		h.writeError(w, http.StatusBadRequest, "decision reason is required and must be at most 500 characters")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	resp, err := h.ledger.DecideReview(ctx, &ledgerv1.DecideReviewRequest{
		PaymentId:   paymentID,
		Decision:    req.Decision,
		Operator:    req.Operator,
		WorkspaceId: authenticatedWorkspace(r.Context()),
		Reason:      req.Reason,
	}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}

	h.writeJSON(w, http.StatusOK, map[string]any{
		"payment_id":              resp.GetPaymentId(),
		"status":                  resp.GetStatus(),
		"followed_recommendation": resp.GetFollowedRecommendation(),
	})
}

// recentPayments backfills the live feed on console load.
func (h *Handler) recentPayments(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	resp, err := h.ledger.GetRecentPayments(ctx, &ledgerv1.GetRecentPaymentsRequest{
		Limit:       queryLimit(r),
		WorkspaceId: authenticatedWorkspace(r.Context()),
		Cursor:      r.URL.Query().Get("cursor"),
	}, grpc.WaitForReady(true))
	if err != nil {
		h.writeGRPCError(w, err)
		return
	}

	type payment struct {
		PaymentID        string   `json:"payment_id"`
		AccountID        string   `json:"account_id"`
		AmountCents      int64    `json:"amount_cents"`
		Currency         string   `json:"currency"`
		Status           string   `json:"status"`
		RiskScore        float64  `json:"risk_score"`
		Reasons          []string `json:"reasons"`
		MerchantCategory string   `json:"merchant_category"`
		CreatedAtUnixMs  int64    `json:"created_at_unix_ms"`
	}
	out := make([]payment, 0, len(resp.GetPayments()))
	for _, p := range resp.GetPayments() {
		out = append(out, payment{
			PaymentID:        p.GetPaymentId(),
			AccountID:        p.GetAccountId(),
			AmountCents:      p.GetAmountCents(),
			Currency:         p.GetCurrency(),
			Status:           p.GetStatus(),
			RiskScore:        p.GetRiskScore(),
			Reasons:          p.GetReasons(),
			MerchantCategory: p.GetMerchantCategory(),
			CreatedAtUnixMs:  p.GetCreatedAtUnixMs(),
		})
	}
	h.writeJSON(w, http.StatusOK, map[string]any{"payments": out, "next_cursor": resp.GetNextCursor()})
}

// queryLimit parses and clamps the limit parameter. ParseInt with a
// 32 bit size makes the int32 conversion safe by construction. The
// ledger clamps again on its side, defense in depth on public input.
func queryLimit(r *http.Request) int32 {
	n, err := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 32)
	if err != nil || n < 0 {
		return 0
	}
	if n > 100 {
		n = 100
	}
	return int32(n)
}

func (h *Handler) writeJSON(w http.ResponseWriter, code int, body any) {
	buf := bufferPool.Get().(*[]byte)
	defer func() {
		*buf = (*buf)[:0]
		bufferPool.Put(buf)
	}()

	data, err := json.Marshal(body)
	if err != nil {
		h.writeError(w, http.StatusInternalServerError, "encoding failed")
		return
	}
	*buf = append(*buf, data...)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(*buf)
}

func (h *Handler) writeError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func (h *Handler) writeGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		h.writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	switch st.Code() {
	case codes.InvalidArgument:
		h.writeError(w, http.StatusBadRequest, st.Message())
	case codes.NotFound:
		h.writeError(w, http.StatusNotFound, st.Message())
	case codes.AlreadyExists:
		h.writeError(w, http.StatusConflict, st.Message())
	case codes.DeadlineExceeded:
		h.writeError(w, http.StatusGatewayTimeout, "authorization timed out")
	default:
		h.logger.Error("ledger call failed", slog.String("error", err.Error()))
		h.writeError(w, http.StatusBadGateway, "authorization unavailable")
	}
}

func (h *Handler) rateLimited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.limiter.allow(clientIP(r)) {
			h.writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		next(w, r)
	}
}

func statusLabel(s ledgerv1.PaymentStatus) string {
	switch s {
	case ledgerv1.PaymentStatus_PAYMENT_STATUS_APPROVED:
		return "approved"
	case ledgerv1.PaymentStatus_PAYMENT_STATUS_DENIED:
		return "denied"
	case ledgerv1.PaymentStatus_PAYMENT_STATUS_MANUAL_REVIEW:
		return "manual_review"
	default:
		return "unknown"
	}
}

func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		return fwd
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
