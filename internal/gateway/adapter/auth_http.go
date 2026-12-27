package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/domain"
	"github.com/huncoding/payment-processor-course/internal/gateway/usecase"
)

const sessionCookieName = "flowstate_session"

type AuthHandler struct {
	service      authService
	logger       *slog.Logger
	secureCookie bool
	limiter      *rateLimiter
}

type authService interface {
	Register(context.Context, usecase.RegisterInput) (domain.User, error)
	Login(context.Context, string, string) (domain.User, string, error)
	CurrentUser(context.Context, string) (domain.User, error)
	HasWorkspaceAccess(context.Context, string, string) (bool, error)
	WorkspaceRole(context.Context, string, string) (string, bool, error)
	ListWorkspaceMembers(context.Context, string) ([]domain.WorkspaceMember, error)
	SetWorkspaceMemberRole(context.Context, string, string, string, string) error
	AddWorkspaceMemberByEmail(context.Context, string, string, string, string) (bool, error)
	AcceptWorkspaceInvitation(context.Context, string, string) error
	ListWorkspaceInvitations(context.Context, string) ([]domain.WorkspaceInvitation, error)
	CancelWorkspaceInvitation(context.Context, string, string, string) error
	ResendWorkspaceInvitation(context.Context, string, string, string) error
	Logout(context.Context, string) error
	VerifyEmail(context.Context, string) error
	ResendVerification(context.Context, string) error
	RequestPasswordReset(context.Context, string) error
	ResetPassword(context.Context, string, string) error
}

func NewAuthHandler(service authService, logger *slog.Logger, secureCookie bool) *AuthHandler {
	return &AuthHandler{
		service:      service,
		logger:       logger,
		secureCookie: secureCookie,
		limiter:      newRateLimiter(10, time.Minute),
	}
}

// WithAuthRateLimit changes the per-client auth request budget. Production defaults
// remain unchanged; isolated integration stacks can raise it for concurrent E2E users.
func (h *AuthHandler) WithAuthRateLimit(requests int, window time.Duration) *AuthHandler {
	if requests > 0 && window > 0 {
		h.limiter = newRateLimiter(requests, window)
	}
	return h
}

func (h *AuthHandler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/register", h.rateLimited(h.register))
	mux.HandleFunc("POST /v1/auth/login", h.rateLimited(h.login))
	mux.HandleFunc("POST /v1/auth/logout", h.logout)
	mux.HandleFunc("GET /v1/auth/me", h.currentUser)
	mux.HandleFunc("POST /v1/auth/email-verification/verify", h.verifyEmail)
	mux.HandleFunc("POST /v1/auth/email-verification/resend", h.rateLimited(h.resendVerification))
	mux.HandleFunc("POST /v1/auth/password-reset/request", h.rateLimited(h.requestPasswordReset))
	mux.HandleFunc("POST /v1/auth/password-reset/confirm", h.resetPassword)
	mux.HandleFunc("POST /v1/auth/workspace/invitations/accept", h.rateLimited(h.acceptWorkspaceInvitation))
	mux.Handle("GET /v1/auth/workspace/members", h.Require(h.requireRoles(http.HandlerFunc(h.listWorkspaceMembers), "owner", "admin")))
	mux.Handle("POST /v1/auth/workspace/members", h.Require(h.requireRoles(http.HandlerFunc(h.addWorkspaceMember), "owner", "admin")))
	mux.Handle("GET /v1/auth/workspace/invitations", h.Require(h.requireRoles(http.HandlerFunc(h.listWorkspaceInvitations), "owner", "admin")))
	mux.Handle("DELETE /v1/auth/workspace/invitations/{id}", h.Require(h.requireRoles(http.HandlerFunc(h.cancelWorkspaceInvitation), "owner", "admin")))
	mux.Handle("POST /v1/auth/workspace/invitations/{id}/resend", h.Require(h.requireRoles(http.HandlerFunc(h.resendWorkspaceInvitation), "owner", "admin")))
	mux.Handle("PUT /v1/auth/workspace/members/{user_id}/role", h.Require(h.requireRoles(http.HandlerFunc(h.setWorkspaceMemberRole), "owner", "admin")))
	return mux
}

func (h *AuthHandler) listWorkspaceInvitations(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListWorkspaceInvitations(r.Context(), authenticatedWorkspace(r.Context()))
	if err != nil {
		h.logger.Error("list workspace invitations", slog.String("error", err.Error()))
		writeJSONError(w, 500, "workspace_invitation_list_failed")
		return
	}
	writeAuthJSON(w, 200, map[string]any{"invitations": items})
}
func (h *AuthHandler) cancelWorkspaceInvitation(w http.ResponseWriter, r *http.Request) {
	actor, _ := authenticatedUser(r.Context())
	err := h.service.CancelWorkspaceInvitation(r.Context(), authenticatedWorkspace(r.Context()), actor.ID, r.PathValue("id"))
	if errors.Is(err, domain.ErrInvalidWorkspaceInvitation) {
		writeJSONError(w, 404, "workspace_invitation_not_found")
		return
	}
	if err != nil {
		writeJSONError(w, 500, "workspace_invitation_cancel_failed")
		return
	}
	w.WriteHeader(204)
}
func (h *AuthHandler) resendWorkspaceInvitation(w http.ResponseWriter, r *http.Request) {
	actor, _ := authenticatedUser(r.Context())
	err := h.service.ResendWorkspaceInvitation(r.Context(), authenticatedWorkspace(r.Context()), actor.ID, r.PathValue("id"))
	if errors.Is(err, domain.ErrInvalidWorkspaceInvitation) {
		writeJSONError(w, 404, "workspace_invitation_not_found")
		return
	}
	if err != nil {
		writeJSONError(w, 500, "workspace_invitation_resend_failed")
		return
	}
	w.WriteHeader(202)
}

func (h *AuthHandler) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			h.clearSessionCookie(w)
			writeJSONError(w, http.StatusUnauthorized, "authentication_required")
			return
		}
		user, err := h.service.CurrentUser(r.Context(), cookie.Value)
		if err != nil {
			if errors.Is(err, domain.ErrInvalidSession) {
				h.clearSessionCookie(w)
				writeJSONError(w, http.StatusUnauthorized, "session_expired")
				return
			}
			h.logger.Error("load authenticated user", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "authentication_unavailable")
			return
		}
		workspaceID := strings.TrimSpace(r.Header.Get("X-Workspace-ID"))
		if workspaceID == "" {
			workspaceID = strings.TrimSpace(r.URL.Query().Get("workspace_id"))
		}
		if workspaceID == "" {
			workspaceID = user.WorkspaceID
		}
		if workspaceID == "" {
			writeJSONError(w, http.StatusForbidden, "workspace_access_denied")
			return
		}
		role, allowed, err := h.service.WorkspaceRole(r.Context(), user.ID, workspaceID)
		if err != nil {
			h.logger.Error("check workspace access", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "workspace_access_unavailable")
			return
		}
		if !allowed {
			writeJSONError(w, http.StatusForbidden, "workspace_access_denied")
			return
		}
		if !requestRoleAllowed(r, role) {
			writeJSONError(w, http.StatusForbidden, "workspace_role_forbidden")
			return
		}
		ctx := context.WithValue(r.Context(), authUserContextKey{}, user)
		ctx = context.WithValue(ctx, workspaceContextKey{}, workspaceID)
		ctx = context.WithValue(ctx, workspaceRoleContextKey{}, role)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *AuthHandler) requireRoles(next http.Handler, roles ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, _ := r.Context().Value(workspaceRoleContextKey{}).(string)
		for _, allowed := range roles {
			if role == allowed {
				next.ServeHTTP(w, r)
				return
			}
		}
		writeJSONError(w, http.StatusForbidden, "workspace_role_forbidden")
	})
}

func requestRoleAllowed(r *http.Request, role string) bool {
	if strings.HasPrefix(r.URL.Path, "/v1/auth/workspace/members") {
		return role == "owner" || role == "admin"
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/accounts":
		return role == "owner" || role == "admin"
	case r.Method == http.MethodPost && r.URL.Path == "/v1/payments":
		return role == "owner" || role == "admin" || role == "operator"
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/reviews/") && strings.HasSuffix(r.URL.Path, "/decision"):
		return role == "owner" || role == "admin" || role == "operator"
	default:
		return role == "owner" || role == "admin" || role == "operator" || role == "viewer"
	}
}

func (h *AuthHandler) listWorkspaceMembers(w http.ResponseWriter, r *http.Request) {
	members, err := h.service.ListWorkspaceMembers(r.Context(), authenticatedWorkspace(r.Context()))
	if err != nil {
		h.logger.Error("list workspace members", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusInternalServerError, "workspace_members_unavailable")
		return
	}
	type memberResponse struct {
		ID        string    `json:"id"`
		FirstName string    `json:"first_name"`
		LastName  string    `json:"last_name"`
		Email     string    `json:"email"`
		Role      string    `json:"role"`
		CreatedAt time.Time `json:"created_at"`
	}
	out := make([]memberResponse, 0, len(members))
	for _, member := range members {
		out = append(out, memberResponse{ID: member.UserID, FirstName: member.FirstName, LastName: member.LastName, Email: member.Email, Role: member.Role, CreatedAt: member.CreatedAt})
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"members": out})
}

func (h *AuthHandler) setWorkspaceMemberRole(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Role string `json:"role"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil || (request.Role != "admin" && request.Role != "operator" && request.Role != "viewer") {
		writeJSONError(w, http.StatusBadRequest, "invalid_workspace_role")
		return
	}
	actor, ok := authenticatedUser(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	actorRole, _ := r.Context().Value(workspaceRoleContextKey{}).(string)
	if actorRole != "owner" && request.Role == "admin" {
		writeJSONError(w, http.StatusForbidden, "workspace_role_forbidden")
		return
	}
	err := h.service.SetWorkspaceMemberRole(r.Context(), authenticatedWorkspace(r.Context()), actor.ID, r.PathValue("user_id"), request.Role)
	switch {
	case errors.Is(err, domain.ErrUserNotFound):
		writeJSONError(w, http.StatusNotFound, "workspace_member_not_found")
	case errors.Is(err, domain.ErrWorkspaceOwnerRole):
		writeJSONError(w, http.StatusForbidden, "workspace_owner_role_protected")
	case err != nil:
		h.logger.Error("set workspace member role", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusInternalServerError, "workspace_role_update_failed")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *AuthHandler) addWorkspaceMember(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil || strings.TrimSpace(request.Email) == "" || (request.Role != "admin" && request.Role != "operator" && request.Role != "viewer") {
		writeJSONError(w, http.StatusBadRequest, "invalid_workspace_member")
		return
	}
	actor, ok := authenticatedUser(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	actorRole, _ := r.Context().Value(workspaceRoleContextKey{}).(string)
	if actorRole != "owner" && request.Role == "admin" {
		writeJSONError(w, http.StatusForbidden, "workspace_role_forbidden")
		return
	}
	invited, err := h.service.AddWorkspaceMemberByEmail(r.Context(), authenticatedWorkspace(r.Context()), actor.ID, strings.TrimSpace(request.Email), request.Role)
	switch {
	case errors.Is(err, domain.ErrInvalidEmail):
		writeJSONError(w, http.StatusBadRequest, "invalid_email")
	case errors.Is(err, domain.ErrMailDelivery):
		authMailFailures.WithLabelValues("workspace_invitation").Inc()
		h.logger.Error("send workspace invitation", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusBadGateway, "workspace_invitation_delivery_failed")
	case err != nil:
		h.logger.Error("add workspace member", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusInternalServerError, "workspace_member_add_failed")
	default:
		if invited {
			writeAuthJSON(w, http.StatusAccepted, map[string]string{"message": "workspace_invitation_sent"})
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func (h *AuthHandler) acceptWorkspaceInvitation(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email string `json:"email"`
		Token string `json:"token"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil || strings.TrimSpace(request.Email) == "" || strings.TrimSpace(request.Token) == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_workspace_invitation")
		return
	}
	if err := h.service.AcceptWorkspaceInvitation(r.Context(), request.Email, request.Token); err != nil {
		switch {
		case errors.Is(err, domain.ErrWorkspaceInviteeNotReady):
			writeJSONError(w, http.StatusConflict, "workspace_invitee_must_verify_email")
		case errors.Is(err, domain.ErrInvalidWorkspaceInvitation):
			writeJSONError(w, http.StatusBadRequest, "invalid_workspace_invitation")
		default:
			h.logger.Error("accept workspace invitation", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "workspace_invitation_accept_failed")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) register(w http.ResponseWriter, r *http.Request) {
	var request struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
		Password  string `json:"password"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	user, err := h.service.Register(r.Context(), usecase.RegisterInput{
		FirstName: request.FirstName,
		LastName:  request.LastName,
		Email:     request.Email,
		Password:  request.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrEmailTaken):
			writeJSONError(w, http.StatusConflict, "email_taken")
		case errors.Is(err, domain.ErrInvalidEmail):
			writeJSONError(w, http.StatusBadRequest, "invalid_email")
		case errors.Is(err, domain.ErrInvalidName):
			writeJSONError(w, http.StatusBadRequest, "invalid_name")
		case errors.Is(err, domain.ErrWeakPassword):
			writeJSONError(w, http.StatusBadRequest, "weak_password")
		default:
			if errors.Is(err, domain.ErrMailDelivery) {
				authMailFailures.WithLabelValues("verification").Inc()
			}
			h.logger.Error("register account", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "account_registration_failed")
		}
		return
	}
	message := "email_verification_sent"
	if user.EmailVerified {
		message = "account_created"
	}
	writeAuthJSON(w, http.StatusCreated, map[string]any{
		"user":    toUserResponse(user),
		"message": message,
	})
}

func (h *AuthHandler) login(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	user, token, err := h.service.Login(r.Context(), request.Email, request.Password)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidCredentials):
			writeJSONError(w, http.StatusUnauthorized, "invalid_credentials")
		case errors.Is(err, domain.ErrEmailNotVerified):
			writeJSONError(w, http.StatusForbidden, "email_not_verified")
		default:
			h.logger.Error("login account", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "authentication_unavailable")
		}
		return
	}
	h.setSessionCookie(w, token)
	writeAuthJSON(w, http.StatusOK, map[string]any{"user": toUserResponse(user)})
}

func (h *AuthHandler) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil {
			h.logger.Error("logout account", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "logout_failed")
			return
		}
	}
	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) currentUser(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeJSONError(w, http.StatusUnauthorized, "authentication_required")
		return
	}
	user, err := h.service.CurrentUser(r.Context(), cookie.Value)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidSession) {
			h.clearSessionCookie(w)
			writeJSONError(w, http.StatusUnauthorized, "session_expired")
			return
		}
		h.logger.Error("load current account", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusInternalServerError, "authentication_unavailable")
		return
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"user": toUserResponse(user)})
}

func (h *AuthHandler) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Token string `json:"token"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.service.VerifyEmail(r.Context(), request.Token); err != nil {
		if errors.Is(err, domain.ErrInvalidEmailToken) {
			writeJSONError(w, http.StatusBadRequest, "invalid_email_verification_token")
			return
		}
		h.logger.Error("verify account email", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusInternalServerError, "email_verification_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) resendVerification(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email string `json:"email"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.service.ResendVerification(r.Context(), request.Email); err != nil {
		if errors.Is(err, domain.ErrMailDelivery) {
			authMailFailures.WithLabelValues("verification").Inc()
		}
		h.logger.Error("resend email verification", slog.String("error", err.Error()))
	}
	writeAuthJSON(w, http.StatusAccepted, map[string]string{
		"message": "verification_email_if_needed",
	})
}

func (h *AuthHandler) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email string `json:"email"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.service.RequestPasswordReset(r.Context(), request.Email); err != nil {
		if errors.Is(err, domain.ErrMailDelivery) {
			authMailFailures.WithLabelValues("password_reset").Inc()
		}
		h.logger.Error("request password reset", slog.String("error", err.Error()))
	}
	writeAuthJSON(w, http.StatusAccepted, map[string]string{
		"message": "password_reset_if_account_exists",
	})
}

func (h *AuthHandler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decodeAuthJSON(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.service.ResetPassword(r.Context(), request.Token, request.Password); err != nil {
		switch {
		case errors.Is(err, domain.ErrWeakPassword):
			writeJSONError(w, http.StatusBadRequest, "weak_password")
		case errors.Is(err, domain.ErrInvalidResetToken):
			writeJSONError(w, http.StatusBadRequest, "invalid_password_reset_token")
		default:
			h.logger.Error("reset account password", slog.String("error", err.Error()))
			writeJSONError(w, http.StatusInternalServerError, "password_reset_failed")
		}
		return
	}
	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) rateLimited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.limiter.allow(remoteClientIP(r)) {
			writeJSONError(w, http.StatusTooManyRequests, "rate_limit_exceeded")
			return
		}
		next(w, r)
	}
}

func (h *AuthHandler) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((12 * time.Hour).Seconds()),
	})
}

func (h *AuthHandler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
}

type userResponse struct {
	ID            string    `json:"id"`
	WorkspaceID   string    `json:"workspace_id"`
	Role          string    `json:"role"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"email_verified"`
	CreatedAt     time.Time `json:"created_at"`
}

func toUserResponse(user domain.User) userResponse {
	return userResponse{
		ID:            user.ID,
		WorkspaceID:   user.WorkspaceID,
		Role:          user.Role,
		FirstName:     user.FirstName,
		LastName:      user.LastName,
		Email:         user.Email,
		EmailVerified: user.EmailVerified,
		CreatedAt:     user.CreatedAt,
	}
}

type authUserContextKey struct{}
type workspaceContextKey struct{}
type workspaceRoleContextKey struct{}

func authenticatedUser(ctx context.Context) (domain.User, bool) {
	user, ok := ctx.Value(authUserContextKey{}).(domain.User)
	return user, ok
}

func authenticatedWorkspace(ctx context.Context) string {
	workspaceID, _ := ctx.Value(workspaceContextKey{}).(string)
	return workspaceID
}

func decodeAuthJSON(w http.ResponseWriter, r *http.Request, target any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<16))
	if err != nil {
		return fmt.Errorf("read auth request: %w", err)
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode auth request: %w", err)
	}
	return nil
}

func writeAuthJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		return
	}
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeAuthJSON(w, status, map[string]string{"error": message})
}

func remoteClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	remoteIP := net.ParseIP(host)
	if remoteIP != nil && (remoteIP.IsPrivate() || remoteIP.IsLoopback()) {
		if forwardedIP := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); forwardedIP != nil {
			return forwardedIP.String()
		}
	}
	if remoteIP != nil {
		return remoteIP.String()
	}
	return host
}
