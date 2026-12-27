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
	workspaceInvited bool
	invitationErr    error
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

func (f *authServiceFake) WorkspaceRole(_ context.Context, userID, workspaceID string) (string, bool, error) {
	if userID != f.user.ID || workspaceID != f.user.WorkspaceID {
		return "", false, nil
	}
	role := f.user.Role
	if role == "" {
		role = "owner"
	}
	return role, true, nil
}
func (f *authServiceFake) ListWorkspaceMembers(context.Context, string) ([]domain.WorkspaceMember, error) {
	return nil, nil
}
func (f *authServiceFake) SetWorkspaceMemberRole(context.Context, string, string, string, string) error {
	return nil
}
func (f *authServiceFake) AddWorkspaceMemberByEmail(context.Context, string, string, string, string) (bool, error) {
	return f.workspaceInvited, nil
}

func (f *authServiceFake) AcceptWorkspaceInvitation(context.Context, string, string) error {
	return f.invitationErr
}
func (*authServiceFake) ListWorkspaceInvitations(context.Context, string) ([]domain.WorkspaceInvitation, error) {
	return nil, nil
}
func (*authServiceFake) CancelWorkspaceInvitation(context.Context, string, string, string) error {
	return nil
}
func (*authServiceFake) ResendWorkspaceInvitation(context.Context, string, string, string) error {
	return nil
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

func TestAuthRequireAppliesWorkspaceRolesToOperations(t *testing.T) {
	tests := []struct {
		name   string
		role   string
		method string
		path   string
		want   int
	}{
		{name: "viewer can read payments", role: "viewer", method: http.MethodGet, path: "/v1/payments/recent", want: http.StatusNoContent},
		{name: "viewer cannot create payments", role: "viewer", method: http.MethodPost, path: "/v1/payments", want: http.StatusForbidden},
		{name: "operator can create payments", role: "operator", method: http.MethodPost, path: "/v1/payments", want: http.StatusNoContent},
		{name: "operator cannot create accounts", role: "operator", method: http.MethodPost, path: "/v1/accounts", want: http.StatusForbidden},
		{name: "admin can create accounts", role: "admin", method: http.MethodPost, path: "/v1/accounts", want: http.StatusNoContent},
		{name: "viewer cannot decide reviews", role: "viewer", method: http.MethodPost, path: "/v1/reviews/payment-1/decision", want: http.StatusForbidden},
		{name: "operator can decide reviews", role: "operator", method: http.MethodPost, path: "/v1/reviews/payment-1/decision", want: http.StatusNoContent},
		{name: "operator cannot manage workspace roles", role: "operator", method: http.MethodGet, path: "/v1/auth/workspace/members", want: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := domain.User{ID: "user-1", WorkspaceID: "workspace-1", Role: tt.role}
			handler := NewAuthHandler(&authServiceFake{user: user}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
			request := httptest.NewRequest(tt.method, tt.path, nil)
			request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "valid"})
			response := httptest.NewRecorder()
			handler.Require(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Fatalf("status = %d, want %d", response.Code, tt.want)
			}
		})
	}
}

func TestAuthRoutesExposeWorkspaceMembersToAdministrators(t *testing.T) {
	user := domain.User{ID: "owner-1", WorkspaceID: "workspace-1", Role: "owner"}
	handler := NewAuthHandler(&authServiceFake{user: user}, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	request := httptest.NewRequest(http.MethodGet, "/v1/auth/workspace/members", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "valid"})
	response := httptest.NewRecorder()
	handler.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"members":[]`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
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

func TestWorkspaceInvitationAcceptEndpoint(t *testing.T) {
	tests := []struct {
		name    string
		service *authServiceFake
		body    string
		status  int
		code    string
	}{
		{name: "accepted", service: &authServiceFake{}, body: `{"email":"new@example.com","token":"valid-token"}`, status: http.StatusNoContent},
		{name: "not verified", service: &authServiceFake{invitationErr: domain.ErrWorkspaceInviteeNotReady}, body: `{"email":"new@example.com","token":"valid-token"}`, status: http.StatusConflict, code: "workspace_invitee_must_verify_email"},
		{name: "invalid token", service: &authServiceFake{invitationErr: domain.ErrInvalidWorkspaceInvitation}, body: `{"email":"new@example.com","token":"bad-token"}`, status: http.StatusBadRequest, code: "invalid_workspace_invitation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewAuthHandler(tt.service, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
			request := httptest.NewRequest(http.MethodPost, "/v1/auth/workspace/invitations/accept", strings.NewReader(tt.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.Routes().ServeHTTP(response, request)
			if response.Code != tt.status || (tt.code != "" && !strings.Contains(response.Body.String(), `"error":"`+tt.code+`"`)) {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestRemoteClientIPOnlyTrustsForwardedHeaderFromPrivateProxy(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xRealIP    string
		want       string
	}{
		{name: "trusted private proxy", remoteAddr: "10.0.0.4:8080", xRealIP: "203.0.113.8", want: "203.0.113.8"},
		{name: "untrusted public peer cannot spoof", remoteAddr: "198.51.100.9:8080", xRealIP: "203.0.113.8", want: "198.51.100.9"},
		{name: "malformed forwarded value falls back", remoteAddr: "127.0.0.1:8080", xRealIP: "not-an-ip", want: "127.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
			request.RemoteAddr = tt.remoteAddr
			request.Header.Set("X-Real-IP", tt.xRealIP)
			if got := remoteClientIP(request); got != tt.want {
				t.Fatalf("remoteClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWorkspaceMemberEndpointSendsInvitationForUnregisteredEmail(t *testing.T) {
	service := &authServiceFake{
		user:             domain.User{ID: "owner-1", WorkspaceID: "workspace-1", Role: "owner"},
		workspaceInvited: true,
	}
	handler := NewAuthHandler(service, slog.New(slog.NewTextHandler(new(strings.Builder), nil)), false)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/workspace/members", strings.NewReader(`{"email":"new@example.com","role":"viewer"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	response := httptest.NewRecorder()

	handler.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"message":"workspace_invitation_sent"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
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
