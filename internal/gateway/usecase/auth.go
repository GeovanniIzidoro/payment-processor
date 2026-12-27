package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huncoding/payment-processor-course/internal/gateway/domain"
)

const (
	sessionLifetime           = 12 * time.Hour
	emailVerificationPeriod   = 24 * time.Hour
	passwordResetPeriod       = 30 * time.Minute
	workspaceInvitationPeriod = 7 * 24 * time.Hour
)

type AuthRepository interface {
	CreateUser(context.Context, string, string, string, string) (domain.User, error)
	CredentialsByEmail(context.Context, string) (domain.Credentials, error)
	UserBySession(context.Context, []byte, time.Time) (domain.User, error)
	HasWorkspaceAccess(context.Context, string, string) (bool, error)
	WorkspaceRole(context.Context, string, string) (string, bool, error)
	ListWorkspaceMembers(context.Context, string) ([]domain.WorkspaceMember, error)
	SetWorkspaceMemberRole(context.Context, string, string, string, string) error
	AddWorkspaceMemberByEmail(context.Context, string, string, string, string) error
	CreateWorkspaceInvitation(context.Context, string, string, string, string, string, []byte, time.Time) error
	ListWorkspaceInvitations(context.Context, string, time.Time) ([]domain.WorkspaceInvitation, error)
	CancelWorkspaceInvitation(context.Context, string, string, string, time.Time) error
	QueueWorkspaceInvitationResend(context.Context, string, string, string, string, []byte, time.Time, time.Time) error
	AcceptWorkspaceInvitation(context.Context, string, []byte, time.Time) error
	CreateSession(context.Context, string, []byte, time.Time) error
	DeleteSession(context.Context, []byte) error
	CreateEmailVerification(context.Context, string, []byte, time.Time) error
	VerifyEmail(context.Context, []byte, time.Time) error
	MarkEmailVerified(context.Context, string, time.Time) error
	DeleteUnverifiedUser(context.Context, string) error
	CreatePasswordReset(context.Context, string, []byte, time.Time) error
	ResetPassword(context.Context, []byte, string, time.Time) error
}

type AuthMailer interface {
	SendVerification(context.Context, string, string) error
	SendPasswordReset(context.Context, string, string) error
	SendWorkspaceInvitation(context.Context, string, string, string) error
}

type AuthService struct {
	repository               AuthRepository
	mailer                   AuthMailer
	now                      func() time.Time
	requireEmailVerification bool
}

func NewAuthService(repository AuthRepository, mailer AuthMailer) *AuthService {
	return &AuthService{
		repository:               repository,
		mailer:                   mailer,
		now:                      time.Now,
		requireEmailVerification: true,
	}
}

// WithEmailVerification configures whether new registrations require email confirmation before login.
func (s *AuthService) WithEmailVerification(required bool) *AuthService {
	s.requireEmailVerification = required
	return s
}

type RegisterInput struct {
	FirstName string
	LastName  string
	Email     string
	Password  string
}

func (s *AuthService) Register(ctx context.Context, input RegisterInput) (domain.User, error) {
	firstName := strings.TrimSpace(input.FirstName)
	lastName := strings.TrimSpace(input.LastName)
	if !validName(firstName) || !validName(lastName) {
		return domain.User{}, domain.ErrInvalidName
	}
	if utf8.RuneCountInString(input.Password) < 12 || len(input.Password) > 1024 {
		return domain.User{}, domain.ErrWeakPassword
	}
	email, err := normalizeEmail(input.Email)
	if err != nil {
		return domain.User{}, err
	}
	passwordHash, err := hashPassword(input.Password)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}
	user, err := s.repository.CreateUser(ctx, firstName, lastName, email, passwordHash)
	if err != nil {
		return domain.User{}, fmt.Errorf("create user: %w", err)
	}
	if !s.requireEmailVerification {
		if err := s.repository.MarkEmailVerified(ctx, user.ID, s.now()); err != nil {
			return domain.User{}, fmt.Errorf("mark email verified: %w", err)
		}
		user.EmailVerified = true
		return user, nil
	}
	token, tokenHash, err := newToken()
	if err != nil {
		if deleteErr := s.repository.DeleteUnverifiedUser(ctx, user.ID); deleteErr != nil {
			return domain.User{}, errors.Join(fmt.Errorf("generate email verification token: %w", err), fmt.Errorf("remove unverified user: %w", deleteErr))
		}
		return domain.User{}, fmt.Errorf("generate email verification token: %w", err)
	}
	if err := s.repository.CreateEmailVerification(ctx, user.ID, tokenHash, s.now().Add(emailVerificationPeriod)); err != nil {
		if deleteErr := s.repository.DeleteUnverifiedUser(ctx, user.ID); deleteErr != nil {
			return domain.User{}, errors.Join(fmt.Errorf("save email verification token: %w", err), fmt.Errorf("remove unverified user: %w", deleteErr))
		}
		return domain.User{}, fmt.Errorf("save email verification token: %w", err)
	}
	if err := s.mailer.SendVerification(ctx, user.Email, token); err != nil {
		if deleteErr := s.repository.DeleteUnverifiedUser(ctx, user.ID); deleteErr != nil {
			return domain.User{}, errors.Join(fmt.Errorf("send email verification: %w", errors.Join(domain.ErrMailDelivery, err)), fmt.Errorf("remove unverified user: %w", deleteErr))
		}
		return domain.User{}, fmt.Errorf("send email verification: %w", errors.Join(domain.ErrMailDelivery, err))
	}
	return user, nil
}

func (s *AuthService) Login(ctx context.Context, email, password string) (domain.User, string, error) {
	normalized, err := normalizeEmail(email)
	if err != nil {
		return domain.User{}, "", domain.ErrInvalidCredentials
	}
	credentials, err := s.repository.CredentialsByEmail(ctx, normalized)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return domain.User{}, "", domain.ErrInvalidCredentials
		}
		return domain.User{}, "", fmt.Errorf("load credentials: %w", err)
	}
	matches, err := verifyPassword(credentials.PasswordHash, password)
	if err != nil {
		return domain.User{}, "", fmt.Errorf("verify password: %w", err)
	}
	if !matches {
		return domain.User{}, "", domain.ErrInvalidCredentials
	}
	if s.requireEmailVerification && !credentials.User.EmailVerified {
		return domain.User{}, "", domain.ErrEmailNotVerified
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return domain.User{}, "", fmt.Errorf("generate session token: %w", err)
	}
	if err := s.repository.CreateSession(ctx, credentials.User.ID, tokenHash, s.now().Add(sessionLifetime)); err != nil {
		return domain.User{}, "", fmt.Errorf("create session: %w", err)
	}
	return credentials.User, token, nil
}

func (s *AuthService) CurrentUser(ctx context.Context, token string) (domain.User, error) {
	if token == "" {
		return domain.User{}, domain.ErrInvalidSession
	}
	return s.repository.UserBySession(ctx, tokenHash(token), s.now())
}

// HasWorkspaceAccess reports whether the authenticated user is an active member
// of the requested workspace. The gateway uses this before forwarding any
// workspace-scoped request to the ledger.
func (s *AuthService) HasWorkspaceAccess(ctx context.Context, userID, workspaceID string) (bool, error) {
	return s.repository.HasWorkspaceAccess(ctx, userID, workspaceID)
}

func (s *AuthService) WorkspaceRole(ctx context.Context, userID, workspaceID string) (string, bool, error) {
	return s.repository.WorkspaceRole(ctx, userID, workspaceID)
}

func (s *AuthService) ListWorkspaceMembers(ctx context.Context, workspaceID string) ([]domain.WorkspaceMember, error) {
	return s.repository.ListWorkspaceMembers(ctx, workspaceID)
}

func (s *AuthService) SetWorkspaceMemberRole(ctx context.Context, workspaceID, actorID, targetID, role string) error {
	if role != "admin" && role != "operator" && role != "viewer" {
		return fmt.Errorf("invalid workspace role")
	}
	return s.repository.SetWorkspaceMemberRole(ctx, workspaceID, actorID, targetID, role)
}

func (s *AuthService) AddWorkspaceMemberByEmail(ctx context.Context, workspaceID, actorID, email, role string) (bool, error) {
	if role != "admin" && role != "operator" && role != "viewer" {
		return false, fmt.Errorf("invalid workspace role")
	}
	normalized, err := normalizeEmail(email)
	if err != nil {
		return false, err
	}
	err = s.repository.AddWorkspaceMemberByEmail(ctx, workspaceID, actorID, normalized, role)
	if !errors.Is(err, domain.ErrUserNotFound) {
		return false, err
	}
	token, hashed, err := newToken()
	if err != nil {
		return false, fmt.Errorf("generate workspace invitation token: %w", err)
	}
	if err := s.repository.CreateWorkspaceInvitation(ctx, workspaceID, actorID, normalized, role, token, hashed, s.now().Add(workspaceInvitationPeriod)); err != nil {
		return false, fmt.Errorf("create workspace invitation: %w", err)
	}
	return true, nil
}

func (s *AuthService) ListWorkspaceInvitations(ctx context.Context, workspaceID string) ([]domain.WorkspaceInvitation, error) {
	return s.repository.ListWorkspaceInvitations(ctx, workspaceID, s.now())
}

func (s *AuthService) CancelWorkspaceInvitation(ctx context.Context, workspaceID, actorID, id string) error {
	return s.repository.CancelWorkspaceInvitation(ctx, workspaceID, actorID, id, s.now())
}

func (s *AuthService) ResendWorkspaceInvitation(ctx context.Context, workspaceID, actorID, id string) error {
	token, hash, err := newToken()
	if err != nil {
		return fmt.Errorf("generate invitation token: %w", err)
	}
	return s.repository.QueueWorkspaceInvitationResend(ctx, workspaceID, actorID, id, token, hash, s.now(), s.now().Add(workspaceInvitationPeriod))
}

func (s *AuthService) AcceptWorkspaceInvitation(ctx context.Context, email, token string) error {
	if token == "" {
		return domain.ErrInvalidWorkspaceInvitation
	}
	normalized, err := normalizeEmail(email)
	if err != nil {
		return domain.ErrInvalidWorkspaceInvitation
	}
	return s.repository.AcceptWorkspaceInvitation(ctx, normalized, tokenHash(token), s.now())
}

func (s *AuthService) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	if err := s.repository.DeleteSession(ctx, tokenHash(token)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *AuthService) VerifyEmail(ctx context.Context, token string) error {
	if token == "" {
		return domain.ErrInvalidEmailToken
	}
	if err := s.repository.VerifyEmail(ctx, tokenHash(token), s.now()); err != nil {
		return fmt.Errorf("verify email: %w", err)
	}
	return nil
}

func (s *AuthService) ResendVerification(ctx context.Context, email string) error {
	if !s.requireEmailVerification {
		return nil
	}
	normalized, err := normalizeEmail(email)
	if err != nil {
		return nil
	}
	credentials, err := s.repository.CredentialsByEmail(ctx, normalized)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil
		}
		return fmt.Errorf("load account for email verification: %w", err)
	}
	if credentials.User.EmailVerified {
		return nil
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return fmt.Errorf("generate email verification token: %w", err)
	}
	if err := s.repository.CreateEmailVerification(ctx, credentials.User.ID, tokenHash, s.now().Add(emailVerificationPeriod)); err != nil {
		return fmt.Errorf("save email verification token: %w", err)
	}
	if err := s.mailer.SendVerification(ctx, credentials.User.Email, token); err != nil {
		return fmt.Errorf("send email verification: %w", errors.Join(domain.ErrMailDelivery, err))
	}
	return nil
}

func (s *AuthService) RequestPasswordReset(ctx context.Context, email string) error {
	normalized, err := normalizeEmail(email)
	if err != nil {
		return nil
	}
	credentials, err := s.repository.CredentialsByEmail(ctx, normalized)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil
		}
		return fmt.Errorf("load account for password reset: %w", err)
	}
	if s.requireEmailVerification && !credentials.User.EmailVerified {
		return nil
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return fmt.Errorf("generate password reset token: %w", err)
	}
	if err := s.repository.CreatePasswordReset(ctx, credentials.User.ID, tokenHash, s.now().Add(passwordResetPeriod)); err != nil {
		return fmt.Errorf("save password reset token: %w", err)
	}
	if err := s.mailer.SendPasswordReset(ctx, credentials.User.Email, token); err != nil {
		return fmt.Errorf("send password reset: %w", errors.Join(domain.ErrMailDelivery, err))
	}
	return nil
}

func (s *AuthService) ResetPassword(ctx context.Context, token, password string) error {
	if utf8.RuneCountInString(password) < 12 || len(password) > 1024 {
		return domain.ErrWeakPassword
	}
	if token == "" {
		return domain.ErrInvalidResetToken
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	if err := s.repository.ResetPassword(ctx, tokenHash(token), passwordHash, s.now()); err != nil {
		return fmt.Errorf("reset password: %w", err)
	}
	return nil
}

func normalizeEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return "", domain.ErrInvalidEmail
	}
	return strings.ToLower(email), nil
}

func validName(value string) bool {
	return value != "" && utf8.RuneCountInString(value) <= 100
}

func newToken() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("read random bytes: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, tokenHash(token), nil
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
