package adapter

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/domain"
	"github.com/huncoding/payment-processor-course/internal/gateway/usecase"
)

type authServiceFake struct {
	user             domain.User
	loginToken       string
	loginErr         error
	currentUserErr   error
	resetPasswordErr error
}

func (f *authServiceFake) Register(context.Context, usecase.RegisterInput) (domain.User, error) {
	return f.user, nil
}

func (f *authServiceFake) Login(context.Context, string, string) (domain.User, string, error) {
	return f.user, f.loginToken, f.loginErr
}

func (f *authServiceFake) CurrentUser(context.Context, string) (domain.User, error) {
	return f.user, f.currentUserErr
}

func (f *authServiceFake) HasWorkspaceAccess(_ context.Context, userID, workspaceID string) (bool, error) {
	return userID == f.user.ID && workspaceID == f.user.WorkspaceID, nil
}

func (*authServiceFake) Logout(context.Context, string) error               { return nil }
func (*authServiceFake) VerifyEmail(context.Context, string) error          { return nil }
func (*authServiceFake) ResendVerification(context.Context, string) error   { return nil }
func (*authServiceFake) RequestPasswordReset(context.Context, string) error { return nil }

func (f *authServiceFake) ResetPassword(context.Context, string, string) error {
	return f.resetPasswordErr
}

func TestAuthLoginSetsSecureSessionCookie(t *testing.T) {
	user := domain.User{
		ID:            "user-1",
		FirstName:     "Ada",
		LastName:      "Lovelace",
		Email:         "ada@example.com",
		EmailVerified: true,
		CreatedAt:     time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	handler := NewAuthHandler(&authServiceFake{user: user, loginToken: "session-token"}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), true)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"ada@example.com","password":"correct horse battery staple"}`))
	response := httptest.NewRecorder()

	handler.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	cookie := response.Result().Cookies()[0]
	if cookie.Name != sessionCookieName || cookie.Value != "session-token" {
		t.Fatalf("cookie = %#v", cookie)
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("cookie security attributes are incomplete: %#v", cookie)
	}
	if !strings.Contains(response.Body.String(), `"email":"ada@example.com"`) {
		t.Fatalf("user response missing: %s", response.Body.String())
	}
}

func TestAuthRequireRejectsExpiredSessionAndClearsCookie(t *testing.T) {
	handler := NewAuthHandler(&authServiceFake{currentUserErr: domain.ErrInvalidSession}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), true)
	request := httptest.NewRequest(http.MethodGet, "/v1/payments/recent", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "expired"})
	response := httptest.NewRecorder()

	handler.Require(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("protected handler ran for an expired session")
	})).ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), `"error":"session_expired"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge >= 0 || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("expired session cookie was not cleared securely: %#v", cookies)
	}
}

func TestAuthResetPasswordUsesStableErrorCode(t *testing.T) {
	service := &authServiceFake{resetPasswordErr: domain.ErrInvalidResetToken}
	handler := NewAuthHandler(service, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/password-reset/confirm", strings.NewReader(`{"token":"expired","password":"a sufficiently long password"}`))
	response := httptest.NewRecorder()

	handler.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"error":"invalid_password_reset_token"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}

func TestAuthResetPasswordClearsExistingSessionCookie(t *testing.T) {
	handler := NewAuthHandler(&authServiceFake{}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), true)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/password-reset/confirm", strings.NewReader(`{"token":"valid","password":"a sufficiently long password"}`))
	response := httptest.NewRecorder()

	handler.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || cookies[0].MaxAge >= 0 || !cookies[0].Secure {
		t.Fatalf("password reset did not clear the session cookie: %#v", cookies)
	}
}

func TestAuthRequirePassesAuthenticatedUser(t *testing.T) {
	user := domain.User{ID: "user-1", WorkspaceID: "workspace-1", FirstName: "Ada"}
	handler := NewAuthHandler(&authServiceFake{user: user}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	request := httptest.NewRequest(http.MethodGet, "/v1/payments/recent", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "valid"})
	response := httptest.NewRecorder()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := authenticatedUser(r.Context())
		if !ok || got.ID != user.ID {
			t.Fatalf("authenticated user = %#v, %v", got, ok)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	handler.Require(next).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
}

func TestAuthRequireRejectsWorkspaceOutsideMembership(t *testing.T) {
	user := domain.User{ID: "user-a", WorkspaceID: "workspace-a"}
	handler := NewAuthHandler(&authServiceFake{user: user}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	request := httptest.NewRequest(http.MethodGet, "/v1/payments/recent", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "valid"})
	request.Header.Set("X-Workspace-ID", "workspace-b")
	response := httptest.NewRecorder()
	nextCalled := false
	handler.Require(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { nextCalled = true })).ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || nextCalled {
		t.Fatalf("cross-workspace request status=%d nextCalled=%t; want 403 and no handler", response.Code, nextCalled)
	}
}

func TestAuthRateLimitReturnsStableError(t *testing.T) {
	handler := NewAuthHandler(&authServiceFake{}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	var status int
	var body string
	for range 11 {
		request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{}`))
		request.RemoteAddr = "192.0.2.10:12345"
		request.Header.Set("X-Real-IP", "192.0.2.10")
		response := httptest.NewRecorder()
		handler.Routes().ServeHTTP(response, request)
		status, body = response.Code, response.Body.String()
	}

	if status != http.StatusTooManyRequests || !strings.Contains(body, `"error":"rate_limit_exceeded"`) {
		t.Fatalf("response = %d %s", status, body)
	}
}

func TestAuthUnexpectedCurrentUserErrorIsNotReportedAsExpired(t *testing.T) {
	handler := NewAuthHandler(&authServiceFake{currentUserErr: errors.New("database unavailable")}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	request := httptest.NewRequest(http.MethodGet, "/v1/auth/me", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session"})
	response := httptest.NewRecorder()

	handler.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), `"error":"session_expired"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
}
