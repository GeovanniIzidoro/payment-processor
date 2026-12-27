package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/infra"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ledgerStub struct {
	authorizeResponse *ledgerv1.AuthorizeResponse
	authorizeError    error
	authorizeRequest  *ledgerv1.AuthorizeRequest

	accountsResponse      *ledgerv1.ListAccountsResponse
	accountsError         error
	accountsRequest       *ledgerv1.ListAccountsRequest
	createAccountResponse *ledgerv1.Account
	createAccountError    error
	createAccountRequest  *ledgerv1.CreateAccountRequest

	reviewsResponse *ledgerv1.ListReviewsResponse
	reviewsError    error
	reviewsRequest  *ledgerv1.ListReviewsRequest

	decisionResponse *ledgerv1.DecideReviewResponse
	decisionError    error
	decisionRequest  *ledgerv1.DecideReviewRequest

	recentResponse  *ledgerv1.GetRecentPaymentsResponse
	recentError     error
	recentRequest   *ledgerv1.GetRecentPaymentsRequest
	historyResponse *ledgerv1.GetAccountHistoryResponse
	historyRequest  *ledgerv1.GetAccountHistoryRequest
}

func (s *ledgerStub) Authorize(_ context.Context, req *ledgerv1.AuthorizeRequest, _ ...grpc.CallOption) (*ledgerv1.AuthorizeResponse, error) {
	s.authorizeRequest = req
	return s.authorizeResponse, s.authorizeError
}

func (s *ledgerStub) ListAccounts(_ context.Context, req *ledgerv1.ListAccountsRequest, _ ...grpc.CallOption) (*ledgerv1.ListAccountsResponse, error) {
	s.accountsRequest = req
	return s.accountsResponse, s.accountsError
}

func (s *ledgerStub) CreateAccount(_ context.Context, req *ledgerv1.CreateAccountRequest, _ ...grpc.CallOption) (*ledgerv1.Account, error) {
	s.createAccountRequest = req
	return s.createAccountResponse, s.createAccountError
}

func (s *ledgerStub) GetAccountHistory(_ context.Context, req *ledgerv1.GetAccountHistoryRequest, _ ...grpc.CallOption) (*ledgerv1.GetAccountHistoryResponse, error) {
	s.historyRequest = req
	return s.historyResponse, nil
}

func (s *ledgerStub) ListReviews(_ context.Context, req *ledgerv1.ListReviewsRequest, _ ...grpc.CallOption) (*ledgerv1.ListReviewsResponse, error) {
	s.reviewsRequest = req
	return s.reviewsResponse, s.reviewsError
}

func (s *ledgerStub) DecideReview(_ context.Context, req *ledgerv1.DecideReviewRequest, _ ...grpc.CallOption) (*ledgerv1.DecideReviewResponse, error) {
	s.decisionRequest = req
	return s.decisionResponse, s.decisionError
}

func (s *ledgerStub) GetRecentPayments(_ context.Context, req *ledgerv1.GetRecentPaymentsRequest, _ ...grpc.CallOption) (*ledgerv1.GetRecentPaymentsResponse, error) {
	s.recentRequest = req
	return s.recentResponse, s.recentError
}

type streamStub struct {
	paymentEvents <-chan []byte
	allEvents     <-chan infra.Event
	paymentID     string
	cancelCalls   int
}

func (s *streamStub) Subscribe(_ string, paymentID string) (<-chan []byte, func()) {
	s.paymentID = paymentID
	return s.paymentEvents, func() { s.cancelCalls++ }
}

func (s *streamStub) SubscribeAll(_ string) (<-chan infra.Event, func()) {
	return s.allEvents, func() { s.cancelCalls++ }
}

func newTestHandler(ledger *ledgerStub, streams *streamStub) *Handler {
	return &Handler{
		ledger:  ledger,
		streams: streams,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		limiter: &rateLimiter{
			limit:    50,
			window:   time.Second,
			counters: make(map[string]windowCounter),
			now:      time.Now,
		},
		timeout: time.Second,
	}
}

func request(method, target, body string) *http.Request {
	return httptest.NewRequest(method, target, strings.NewReader(body))
}

func decodeBody[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var body T
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response body: %v; body=%q", err, recorder.Body.String())
	}
	return body
}

func TestNewHandler(t *testing.T) {
	h := NewHandler(&ledgerStub{}, &streamStub{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if h.ledger == nil || h.streams == nil || h.logger == nil || h.limiter == nil {
		t.Fatal("NewHandler did not initialize dependencies")
	}
	if h.limiter.limit != 50 || h.limiter.window != time.Second || h.timeout != 5*time.Second {
		t.Fatalf("unexpected handler configuration: limiter=%+v timeout=%s", h.limiter, h.timeout)
	}
}

func TestRoutes(t *testing.T) {
	h := newTestHandler(&ledgerStub{
		authorizeResponse: &ledgerv1.AuthorizeResponse{PaymentId: "p1"},
		reviewsResponse:   &ledgerv1.ListReviewsResponse{},
		decisionResponse:  &ledgerv1.DecideReviewResponse{},
		recentResponse:    &ledgerv1.GetRecentPaymentsResponse{},
	}, &streamStub{
		paymentEvents: make(chan []byte),
		allEvents:     make(chan infra.Event),
	})
	routes := h.Routes()

	t.Run("health", func(t *testing.T) {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, request(http.MethodGet, "/healthz", ""))
		if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
			t.Fatalf("health response = %d %q", rec.Code, rec.Body.String())
		}
	})
	t.Run("metrics", func(t *testing.T) {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, request(http.MethodGet, "/metrics", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("metrics status = %d, want 200", rec.Code)
		}
	})
	t.Run("payment", func(t *testing.T) {
		req := request(http.MethodPost, "/v1/payments", `{"account_id":"a1"}`)
		req.Header.Set("Idempotency-Key", "key")
		req.RemoteAddr = "192.0.2.1:1234"
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("payment status = %d, body=%s", rec.Code, rec.Body.String())
		}
	})
	t.Run("recent payments", func(t *testing.T) {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, request(http.MethodGet, "/v1/payments/recent", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("recent status = %d", rec.Code)
		}
	})
	t.Run("reviews", func(t *testing.T) {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, request(http.MethodGet, "/v1/reviews", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("reviews status = %d", rec.Code)
		}
	})
	t.Run("decision", func(t *testing.T) {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, request(http.MethodPost, "/v1/reviews/p1/decision", `{"decision":"approved","reason":"confirmed by reviewer"}`))
		if rec.Code != http.StatusOK {
			t.Fatalf("decision status = %d", rec.Code)
		}
	})
}

func TestCreatePayment(t *testing.T) {
	tests := []struct {
		name       string
		key        string
		body       string
		ledgerErr  error
		response   *ledgerv1.AuthorizeResponse
		wantStatus int
		wantError  string
	}{
		{name: "missing idempotency key", body: `{}`, wantStatus: http.StatusBadRequest, wantError: "Idempotency-Key header is required"},
		{name: "invalid json", key: "key", body: `{`, wantStatus: http.StatusBadRequest, wantError: "invalid json body"},
		{name: "oversized json", key: "key", body: strings.Repeat("x", (1<<20)+1), wantStatus: http.StatusBadRequest, wantError: "invalid json body"},
		{name: "successful authorization", key: "key", body: `{"account_id":"a1","card_fingerprint":"fp","amount_cents":321,"currency":"USD","merchant_category":"retail"}`, response: &ledgerv1.AuthorizeResponse{PaymentId: "p1", Status: ledgerv1.PaymentStatus_PAYMENT_STATUS_APPROVED, RiskScore: 0.25, Reasons: []string{"ok"}, Replayed: true}, wantStatus: http.StatusCreated},
		{name: "non grpc error", key: "key", body: `{}`, ledgerErr: errors.New("connection failed"), wantStatus: http.StatusInternalServerError, wantError: "internal error"},
		{name: "invalid argument", key: "key", body: `{}`, ledgerErr: status.Error(codes.InvalidArgument, "bad request"), wantStatus: http.StatusBadRequest, wantError: "bad request"},
		{name: "not found", key: "key", body: `{}`, ledgerErr: status.Error(codes.NotFound, "missing"), wantStatus: http.StatusNotFound, wantError: "missing"},
		{name: "already exists", key: "key", body: `{}`, ledgerErr: status.Error(codes.AlreadyExists, "duplicate"), wantStatus: http.StatusConflict, wantError: "duplicate"},
		{name: "deadline", key: "key", body: `{}`, ledgerErr: status.Error(codes.DeadlineExceeded, "deadline"), wantStatus: http.StatusGatewayTimeout, wantError: "authorization timed out"},
		{name: "upstream failure", key: "key", body: `{}`, ledgerErr: status.Error(codes.Unavailable, "unavailable"), wantStatus: http.StatusBadGateway, wantError: "authorization unavailable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ledger := &ledgerStub{authorizeResponse: tt.response, authorizeError: tt.ledgerErr}
			h := newTestHandler(ledger, &streamStub{})
			req := request(http.MethodPost, "/v1/payments", tt.body)
			req.Header.Set("Idempotency-Key", tt.key)
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
			rec := httptest.NewRecorder()
			h.createPayment(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantError != "" {
				body := decodeBody[map[string]string](t, rec)
				if body["error"] != tt.wantError {
					t.Fatalf("error = %q, want %q", body["error"], tt.wantError)
				}
			}
			if tt.name == "successful authorization" {
				if ledger.authorizeRequest.GetClientIp() != "203.0.113.7" ||
					ledger.authorizeRequest.GetIdempotencyKey() != "key" ||
					ledger.authorizeRequest.GetMerchantCategory() != "retail" {
					t.Fatalf("unexpected authorize request: %+v", ledger.authorizeRequest)
				}
				body := decodeBody[paymentResponse](t, rec)
				if body.PaymentID != "p1" || body.Status != "approved" || body.RiskScore != 0.25 || !body.Replayed {
					t.Fatalf("unexpected payment response: %+v", body)
				}
			}
		})
	}
}

func TestStreamReview(t *testing.T) {
	t.Run("missing payment id", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{}, &streamStub{})
		rec := httptest.NewRecorder()
		h.streamReview(rec, request(http.MethodGet, "/stream", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("writer without flusher", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{}, &streamStub{})
		rec := &plainResponseWriter{header: make(http.Header)}
		req := request(http.MethodGet, "/stream", "")
		req.SetPathValue("payment_id", "p1")
		h.streamReview(rec, req)
		if rec.code != http.StatusInternalServerError {
			t.Fatalf("status = %d", rec.code)
		}
	})
	t.Run("event then closed channel", func(t *testing.T) {
		events := make(chan []byte, 1)
		events <- []byte(`{"progress":true}`)
		close(events)
		streams := &streamStub{paymentEvents: events}
		h := newTestHandler(&ledgerStub{}, streams)
		rec := httptest.NewRecorder()
		req := request(http.MethodGet, "/stream", "")
		req.SetPathValue("payment_id", "p1")
		h.streamReview(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "event: progress\ndata: {\"progress\":true}") {
			t.Fatalf("unexpected SSE response: %d %q", rec.Code, rec.Body.String())
		}
		if streams.paymentID != "p1" || streams.cancelCalls != 1 {
			t.Fatalf("subscription state: id=%q cancels=%d", streams.paymentID, streams.cancelCalls)
		}
	})
	t.Run("context cancellation and heartbeat", func(t *testing.T) {
		oldInterval := sseHeartbeatInterval
		sseHeartbeatInterval = time.Millisecond
		defer func() { sseHeartbeatInterval = oldInterval }()
		streams := &streamStub{paymentEvents: make(chan []byte)}
		h := newTestHandler(&ledgerStub{}, streams)
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(10*time.Millisecond, cancel)
		rec := httptest.NewRecorder()
		req := request(http.MethodGet, "/stream", "").WithContext(ctx)
		req.SetPathValue("payment_id", "p1")
		h.streamReview(rec, req)
		if !strings.Contains(rec.Body.String(), ": heartbeat") || streams.cancelCalls != 1 {
			t.Fatalf("heartbeat/cancel missing: body=%q cancels=%d", rec.Body.String(), streams.cancelCalls)
		}
	})
	t.Run("write error", func(t *testing.T) {
		events := make(chan []byte, 1)
		events <- []byte("payload")
		streams := &streamStub{paymentEvents: events}
		h := newTestHandler(&ledgerStub{}, streams)
		rec := &failingFlusher{header: make(http.Header), failAfter: 2}
		req := request(http.MethodGet, "/stream", "")
		req.SetPathValue("payment_id", "p1")
		h.streamReview(rec, req)
		if streams.cancelCalls != 1 {
			t.Fatalf("cancel calls = %d, want 1", streams.cancelCalls)
		}
	})
	t.Run("heartbeat write error", func(t *testing.T) {
		oldInterval := sseHeartbeatInterval
		sseHeartbeatInterval = time.Millisecond
		defer func() { sseHeartbeatInterval = oldInterval }()
		h := newTestHandler(&ledgerStub{}, &streamStub{paymentEvents: make(chan []byte)})
		rec := &failingFlusher{header: make(http.Header), failAfter: 2}
		req := request(http.MethodGet, "/stream", "").WithContext(context.Background())
		req.SetPathValue("payment_id", "p1")
		h.streamReview(rec, req)
		if rec.writes < 2 {
			t.Fatalf("writes = %d, want heartbeat write", rec.writes)
		}
	})
}

func TestStreamAll(t *testing.T) {
	t.Run("writer without flusher", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{}, &streamStub{})
		rec := &plainResponseWriter{header: make(http.Header)}
		h.streamAll(rec, request(http.MethodGet, "/events", ""))
		if rec.code != http.StatusInternalServerError {
			t.Fatalf("status = %d", rec.code)
		}
	})
	t.Run("event and channel close", func(t *testing.T) {
		events := make(chan infra.Event, 1)
		events <- infra.Event{Kind: "payment.created", Payload: []byte(`{"payment_id":"p1"}`)}
		close(events)
		streams := &streamStub{allEvents: events}
		h := newTestHandler(&ledgerStub{}, streams)
		rec := httptest.NewRecorder()
		h.streamAll(rec, request(http.MethodGet, "/events", ""))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "event: payment.created") {
			t.Fatalf("unexpected SSE response: %d %q", rec.Code, rec.Body.String())
		}
		if streams.cancelCalls != 1 {
			t.Fatalf("cancel calls = %d, want 1", streams.cancelCalls)
		}
	})
	t.Run("heartbeat and context cancellation", func(t *testing.T) {
		oldInterval := sseHeartbeatInterval
		sseHeartbeatInterval = time.Millisecond
		defer func() { sseHeartbeatInterval = oldInterval }()
		streams := &streamStub{allEvents: make(chan infra.Event)}
		h := newTestHandler(&ledgerStub{}, streams)
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(10*time.Millisecond, cancel)
		rec := httptest.NewRecorder()
		h.streamAll(rec, request(http.MethodGet, "/events", "").WithContext(ctx))
		if !strings.Contains(rec.Body.String(), ": heartbeat") || streams.cancelCalls != 1 {
			t.Fatalf("heartbeat/cancel missing: body=%q cancels=%d", rec.Body.String(), streams.cancelCalls)
		}
	})
	t.Run("write error", func(t *testing.T) {
		events := make(chan infra.Event, 1)
		events <- infra.Event{Kind: "payment.created", Payload: []byte("payload")}
		h := newTestHandler(&ledgerStub{}, &streamStub{allEvents: events})
		h.streamAll(&failingFlusher{header: make(http.Header), failAfter: 2}, request(http.MethodGet, "/events", ""))
	})
	t.Run("heartbeat write error", func(t *testing.T) {
		oldInterval := sseHeartbeatInterval
		sseHeartbeatInterval = time.Millisecond
		defer func() { sseHeartbeatInterval = oldInterval }()
		h := newTestHandler(&ledgerStub{}, &streamStub{allEvents: make(chan infra.Event)})
		h.streamAll(&failingFlusher{header: make(http.Header), failAfter: 2}, request(http.MethodGet, "/events", ""))
	})
}

func TestListReviews(t *testing.T) {
	ledger := &ledgerStub{reviewsResponse: &ledgerv1.ListReviewsResponse{Reviews: []*ledgerv1.Review{
		{PaymentId: "p1", AccountId: "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6", AccountName: "Primary account", Status: "pending", Report: "report", Recommendation: "approve", Decision: "approved", DecidedBy: "operator", AmountCents: 500, Currency: "USD", MerchantCategory: "retail", RiskScore: 0.6, CreatedAtUnixMs: 100, UpdatedAtUnixMs: 200},
	}}}
	h := newTestHandler(ledger, &streamStub{})
	rec := httptest.NewRecorder()
	h.listReviews(rec, request(http.MethodGet, "/reviews?status=pending&limit=200", ""))
	if rec.Code != http.StatusOK || ledger.reviewsRequest.Status != "pending" || ledger.reviewsRequest.Limit != 100 {
		t.Fatalf("status/request = %d/%+v", rec.Code, ledger.reviewsRequest)
	}
	body := decodeBody[struct {
		Reviews    []map[string]any `json:"reviews"`
		NextCursor string           `json:"next_cursor"`
	}](t, rec)
	if len(body.Reviews) != 1 || body.Reviews[0]["payment_id"] != "p1" || body.Reviews[0]["account_id"] != "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6" || body.Reviews[0]["account_name"] != "Primary account" {
		t.Fatalf("unexpected reviews response: %+v", body)
	}
}

func TestAccounts(t *testing.T) {
	createdAt := time.UnixMilli(1700000000000).UTC()
	account := &ledgerv1.Account{AccountId: "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6", OwnerName: "Primary account", Currency: "BRL", CreatedAtUnixMs: createdAt.UnixMilli()}
	ledger := &ledgerStub{
		accountsResponse:      &ledgerv1.ListAccountsResponse{Accounts: []*ledgerv1.Account{account}},
		createAccountResponse: account,
	}
	h := newTestHandler(ledger, &streamStub{})

	listRecorder := httptest.NewRecorder()
	h.listAccounts(listRecorder, request(http.MethodGet, "/accounts?limit=200", ""))
	if listRecorder.Code != http.StatusOK || ledger.accountsRequest.GetLimit() != 100 {
		t.Fatalf("list status/limit = %d/%d", listRecorder.Code, ledger.accountsRequest.GetLimit())
	}
	listBody := decodeBody[struct {
		Accounts   []map[string]any `json:"accounts"`
		NextCursor string           `json:"next_cursor"`
	}](t, listRecorder)
	if listBody.Accounts[0]["account_id"] != account.GetAccountId() || listBody.Accounts[0]["owner_name"] != account.GetOwnerName() {
		t.Fatalf("unexpected list response: %+v", listBody)
	}

	createRecorder := httptest.NewRecorder()
	h.createAccount(createRecorder, request(http.MethodPost, "/accounts", `{"owner_name":"Primary account","currency":"BRL"}`))
	if createRecorder.Code != http.StatusCreated || ledger.createAccountRequest.GetOwnerName() != account.GetOwnerName() || ledger.createAccountRequest.GetCurrency() != account.GetCurrency() {
		t.Fatalf("create status/request = %d/%+v", createRecorder.Code, ledger.createAccountRequest)
	}
	createBody := decodeBody[map[string]any](t, createRecorder)
	if createBody["account_id"] != account.GetAccountId() || createBody["owner_name"] != account.GetOwnerName() {
		t.Fatalf("unexpected create response: %+v", createBody)
	}
}

func TestAccountHistoryReturnsStableJSONAndWorkspaceScope(t *testing.T) {
	ledger := &ledgerStub{historyResponse: &ledgerv1.GetAccountHistoryResponse{Entries: []*ledgerv1.HistoryEntry{{
		PaymentId: "payment-1", AmountCents: 1250, Currency: "BRL", Status: "approved", MerchantCategory: "electronics", ClientIp: "192.0.2.10", OccurredAtUnixMs: 1700000000000,
	}}}}
	handler := newTestHandler(ledger, &streamStub{})
	ctx := context.WithValue(context.Background(), workspaceContextKey{}, "workspace-1")
	req := request(http.MethodGet, "/v1/accounts/account-1/history", "").WithContext(ctx)
	req.SetPathValue("account_id", "account-1")
	response := httptest.NewRecorder()
	handler.accountHistory(response, req)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"payment_id":"payment-1"`) || strings.Contains(response.Body.String(), `"PaymentId"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	if ledger.historyRequest.GetWorkspaceId() != "workspace-1" || ledger.historyRequest.GetAccountId() != "account-1" {
		t.Fatalf("history request = %#v", ledger.historyRequest)
	}
}

func TestListReviewsError(t *testing.T) {
	h := newTestHandler(&ledgerStub{reviewsError: status.Error(codes.NotFound, "queue missing")}, &streamStub{})
	rec := httptest.NewRecorder()
	h.listReviews(rec, request(http.MethodGet, "/reviews", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestDecideReview(t *testing.T) {
	t.Run("missing payment id", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{}, &streamStub{})
		rec := httptest.NewRecorder()
		h.decideReview(rec, request(http.MethodPost, "/decision", `{}`))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("invalid body", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{}, &streamStub{})
		req := request(http.MethodPost, "/decision", `{`)
		req.SetPathValue("payment_id", "p1")
		rec := httptest.NewRecorder()
		h.decideReview(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("oversized body", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{}, &streamStub{})
		req := request(http.MethodPost, "/decision", strings.Repeat("x", (1<<16)+1))
		req.SetPathValue("payment_id", "p1")
		rec := httptest.NewRecorder()
		h.decideReview(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("success", func(t *testing.T) {
		ledger := &ledgerStub{decisionResponse: &ledgerv1.DecideReviewResponse{PaymentId: "p1", Status: "approved", FollowedRecommendation: true}}
		h := newTestHandler(ledger, &streamStub{})
		req := request(http.MethodPost, "/decision", `{"decision":"approved","operator":"op","reason":"reviewed customer evidence"}`)
		req.SetPathValue("payment_id", "p1")
		rec := httptest.NewRecorder()
		h.decideReview(rec, req)
		if rec.Code != http.StatusOK || ledger.decisionRequest.GetOperator() != "op" {
			t.Fatalf("status/request = %d/%+v", rec.Code, ledger.decisionRequest)
		}
	})
	t.Run("ledger error", func(t *testing.T) {
		h := newTestHandler(&ledgerStub{decisionError: status.Error(codes.AlreadyExists, "decided")}, &streamStub{})
		req := request(http.MethodPost, "/decision", `{"decision":"denied","reason":"confirmed unauthorized activity"}`)
		req.SetPathValue("payment_id", "p1")
		rec := httptest.NewRecorder()
		h.decideReview(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d", rec.Code)
		}
	})
}

func TestRecentPayments(t *testing.T) {
	ledger := &ledgerStub{recentResponse: &ledgerv1.GetRecentPaymentsResponse{Payments: []*ledgerv1.RecentPayment{
		{PaymentId: "p1", AccountId: "a1", AmountCents: 500, Currency: "USD", Status: "approved", RiskScore: 0.2, Reasons: []string{"ok"}, MerchantCategory: "retail", CreatedAtUnixMs: 123},
	}}}
	h := newTestHandler(ledger, &streamStub{})
	rec := httptest.NewRecorder()
	h.recentPayments(rec, request(http.MethodGet, "/recent?limit=5", ""))
	if rec.Code != http.StatusOK || ledger.recentRequest.Limit != 5 {
		t.Fatalf("status/request = %d/%+v", rec.Code, ledger.recentRequest)
	}
	body := decodeBody[struct {
		Payments   []map[string]any `json:"payments"`
		NextCursor string           `json:"next_cursor"`
	}](t, rec)
	if len(body.Payments) != 1 || body.Payments[0]["account_id"] != "a1" {
		t.Fatalf("unexpected recent payments response: %+v", body)
	}
}

func TestRecentPaymentsError(t *testing.T) {
	h := newTestHandler(&ledgerStub{recentError: status.Error(codes.Unavailable, "offline")}, &streamStub{})
	rec := httptest.NewRecorder()
	h.recentPayments(rec, request(http.MethodGet, "/recent", ""))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestQueryLimit(t *testing.T) {
	tests := []struct {
		value string
		want  int32
	}{
		{value: "", want: 0},
		{value: "bad", want: 0},
		{value: "-1", want: 0},
		{value: "0", want: 0},
		{value: "42", want: 42},
		{value: "101", want: 100},
		{value: "2147483648", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			got := queryLimit(request(http.MethodGet, "/?limit="+tt.value, ""))
			if got != tt.want {
				t.Fatalf("queryLimit() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestWriteJSON(t *testing.T) {
	h := newTestHandler(&ledgerStub{}, &streamStub{})
	t.Run("success", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.writeJSON(rec, http.StatusAccepted, map[string]string{"value": "ok"})
		if rec.Code != http.StatusAccepted || rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != `{"value":"ok"}` {
			t.Fatalf("unexpected JSON response: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	})
	t.Run("encoding error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.writeJSON(rec, http.StatusOK, make(chan int))
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "encoding failed") {
			t.Fatalf("unexpected encoding error response: %d %q", rec.Code, rec.Body.String())
		}
	})
}

func TestRateLimited(t *testing.T) {
	h := newTestHandler(&ledgerStub{}, &streamStub{})
	h.limiter = &rateLimiter{limit: 1, window: time.Second, counters: make(map[string]windowCounter), now: time.Now}
	called := false
	handler := h.rateLimited(func(http.ResponseWriter, *http.Request) { called = true })
	rec := httptest.NewRecorder()
	req := request(http.MethodPost, "/", "")
	req.RemoteAddr = "192.0.2.4:10"
	handler.ServeHTTP(rec, req)
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("allowed handler called=%v status=%d", called, rec.Code)
	}

	called = false
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if called || rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limited handler called=%v status=%d", called, rec.Code)
	}
}

func TestStatusLabel(t *testing.T) {
	tests := []struct {
		status ledgerv1.PaymentStatus
		want   string
	}{
		{ledgerv1.PaymentStatus_PAYMENT_STATUS_APPROVED, "approved"},
		{ledgerv1.PaymentStatus_PAYMENT_STATUS_DENIED, "denied"},
		{ledgerv1.PaymentStatus_PAYMENT_STATUS_MANUAL_REVIEW, "manual_review"},
		{ledgerv1.PaymentStatus_PAYMENT_STATUS_UNSPECIFIED, "unknown"},
	}
	for _, tt := range tests {
		if got := statusLabel(tt.status); got != tt.want {
			t.Errorf("statusLabel(%v) = %q, want %q", tt.status, got, tt.want)
		}
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name       string
		forwarded  string
		remoteAddr string
		want       string
	}{
		{name: "forwarded header", forwarded: "203.0.113.1", remoteAddr: "192.0.2.1:8080", want: "203.0.113.1"},
		{name: "remote host", remoteAddr: "192.0.2.1:8080", want: "192.0.2.1"},
		{name: "invalid remote address", remoteAddr: "not-an-address", want: "not-an-address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := request(http.MethodGet, "/", "")
			req.Header.Set("X-Forwarded-For", tt.forwarded)
			req.RemoteAddr = tt.remoteAddr
			if got := clientIP(req); got != tt.want {
				t.Fatalf("clientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

type plainResponseWriter struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (w *plainResponseWriter) Header() http.Header { return w.header }

func (w *plainResponseWriter) WriteHeader(code int) { w.code = code }

func (w *plainResponseWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

type failingFlusher struct {
	header    http.Header
	code      int
	writes    int
	failAfter int
}

func (w *failingFlusher) Header() http.Header { return w.header }

func (w *failingFlusher) WriteHeader(code int) { w.code = code }

func (w *failingFlusher) Write(p []byte) (int, error) {
	w.writes++
	if w.writes >= w.failAfter {
		return 0, errors.New("write failed")
	}
	return len(p), nil
}

func (w *failingFlusher) Flush() {}
