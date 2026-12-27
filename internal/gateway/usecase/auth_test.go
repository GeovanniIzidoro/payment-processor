package usecase

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/domain"
)

type authRepositoryFake struct {
	user                 domain.User
	credentials          domain.Credentials
	emailTokenHash       []byte
	resetTokenHash       []byte
	sessionTokenHash     []byte
	sessionExpiresAt     time.Time
	passwordResetExpires time.Time
	deletedUnverified    bool
	createdUsers         int
	memberErr            error
	invitationHash       []byte
	invitationToken      string
	invitationEmail      string
	invitationExpiresAt  time.Time
}

func (f *authRepositoryFake) CreateUser(_ context.Context, firstName, lastName, email, passwordHash string) (domain.User, error) {
	if f.createdUsers > 0 {
		return domain.User{}, domain.ErrEmailTaken
	}
	f.createdUsers++
	f.user = domain.User{ID: "user-1", WorkspaceID: "workspace-1", FirstName: firstName, LastName: lastName, Email: email}
	f.credentials = domain.Credentials{User: f.user, PasswordHash: passwordHash}
	return f.user, nil
}

func (f *authRepositoryFake) CredentialsByEmail(_ context.Context, email string) (domain.Credentials, error) {
	if email != f.credentials.User.Email {
		return domain.Credentials{}, domain.ErrUserNotFound
	}
	return f.credentials, nil
}

func (f *authRepositoryFake) UserBySession(_ context.Context, tokenHash []byte, now time.Time) (domain.User, error) {
	if !bytes.Equal(tokenHash, f.sessionTokenHash) || !now.Before(f.sessionExpiresAt) {
		return domain.User{}, domain.ErrInvalidSession
	}
	return f.user, nil
}

func (f *authRepositoryFake) HasWorkspaceAccess(_ context.Context, userID, workspaceID string) (bool, error) {
	return userID == f.user.ID && workspaceID == f.user.WorkspaceID, nil
}

func (f *authRepositoryFake) WorkspaceRole(_ context.Context, userID, workspaceID string) (string, bool, error) {
	return "owner", userID == f.user.ID && workspaceID == f.user.WorkspaceID, nil
}
func (f *authRepositoryFake) ListWorkspaceMembers(context.Context, string) ([]domain.WorkspaceMember, error) {
	return nil, nil
}
func (f *authRepositoryFake) SetWorkspaceMemberRole(context.Context, string, string, string, string) error {
	return nil
}
func (f *authRepositoryFake) AddWorkspaceMemberByEmail(_ context.Context, _, _, email, _ string) error {
	if f.memberErr != nil {
		return f.memberErr
	}
	if email != f.credentials.User.Email {
		return domain.ErrUserNotFound
	}
	return nil
}

func (f *authRepositoryFake) CreateWorkspaceInvitation(_ context.Context, _, _, email, _, token string, hash []byte, expiresAt time.Time) error {
	f.invitationEmail, f.invitationHash, f.invitationExpiresAt = email, hash, expiresAt
	f.invitationToken = token
	return nil
}
func (f *authRepositoryFake) ListWorkspaceInvitations(context.Context, string, time.Time) ([]domain.WorkspaceInvitation, error) {
	return nil, nil
}
func (f *authRepositoryFake) CancelWorkspaceInvitation(context.Context, string, string, string, time.Time) error {
	return nil
}
func (f *authRepositoryFake) QueueWorkspaceInvitationResend(context.Context, string, string, string, string, []byte, time.Time, time.Time) error {
	return nil
}

func (f *authRepositoryFake) AcceptWorkspaceInvitation(_ context.Context, email string, hash []byte, now time.Time) error {
	if email != f.invitationEmail || !bytes.Equal(hash, f.invitationHash) || !now.Before(f.invitationExpiresAt) {
		return domain.ErrInvalidWorkspaceInvitation
	}
	return nil
}

func (f *authRepositoryFake) CreateSession(_ context.Context, _ string, tokenHash []byte, expiresAt time.Time) error {
	f.sessionTokenHash = tokenHash
	f.sessionExpiresAt = expiresAt
	return nil
}

func (f *authRepositoryFake) DeleteSession(_ context.Context, tokenHash []byte) error {
	if bytes.Equal(tokenHash, f.sessionTokenHash) {
		f.sessionTokenHash = nil
	}
	return nil
}

func (f *authRepositoryFake) CreateEmailVerification(_ context.Context, _ string, tokenHash []byte, _ time.Time) error {
	f.emailTokenHash = tokenHash
	return nil
}

func (f *authRepositoryFake) VerifyEmail(_ context.Context, tokenHash []byte, _ time.Time) error {
	if !bytes.Equal(tokenHash, f.emailTokenHash) || len(tokenHash) == 0 {
		return domain.ErrInvalidEmailToken
	}
	f.credentials.User.EmailVerified = true
	f.user.EmailVerified = true
	f.emailTokenHash = nil
	return nil
}

func (f *authRepositoryFake) MarkEmailVerified(_ context.Context, _ string, _ time.Time) error {
	f.credentials.User.EmailVerified = true
	f.user.EmailVerified = true
	return nil
}

func (f *authRepositoryFake) DeleteUnverifiedUser(_ context.Context, _ string) error {
	f.deletedUnverified = true
	return nil
}

func (f *authRepositoryFake) CreatePasswordReset(_ context.Context, _ string, tokenHash []byte, expiresAt time.Time) error {
	f.resetTokenHash = tokenHash
	f.passwordResetExpires = expiresAt
	return nil
}

func (f *authRepositoryFake) ResetPassword(_ context.Context, tokenHash []byte, passwordHash string, now time.Time) error {
	if !bytes.Equal(tokenHash, f.resetTokenHash) || !now.Before(f.passwordResetExpires) {
		return domain.ErrInvalidResetToken
	}
	f.credentials.PasswordHash = passwordHash
	f.resetTokenHash = nil
	f.sessionTokenHash = nil
	return nil
}

type authMailerFake struct {
	verificationToken string
	resetToken        string
	invitationToken   string
	invitationRole    string
	err               error
}

func (f *authMailerFake) SendVerification(_ context.Context, _, token string) error {
	f.verificationToken = token
	return f.err
}

func (f *authMailerFake) SendPasswordReset(_ context.Context, _, token string) error {
	f.resetToken = token
	return f.err
}

func (f *authMailerFake) SendWorkspaceInvitation(_ context.Context, _, token, role string) error {
	f.invitationToken, f.invitationRole = token, role
	return f.err
}

func TestWorkspaceInvitationForNewUserCanBeAcceptedAfterRegistration(t *testing.T) {
	repository := &authRepositoryFake{}
	mailer := &authMailerFake{}
	service := NewAuthService(repository, mailer)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }

	invited, err := service.AddWorkspaceMemberByEmail(context.Background(), "workspace-1", "owner-1", "New.User@example.com", "viewer")
	if err != nil || !invited {
		t.Fatalf("AddWorkspaceMemberByEmail() = invited %v, error %v", invited, err)
	}
	if repository.invitationToken == "" {
		t.Fatal("invitation token was not queued for delivery")
	}
	if repository.invitationEmail != "new.user@example.com" || !repository.invitationExpiresAt.Equal(now.Add(workspaceInvitationPeriod)) {
		t.Fatalf("stored invitation = email %q expiry %v", repository.invitationEmail, repository.invitationExpiresAt)
	}

	if err := service.AcceptWorkspaceInvitation(context.Background(), "NEW.USER@example.com", repository.invitationToken); err != nil {
		t.Fatalf("AcceptWorkspaceInvitation() error = %v", err)
	}
	if err := service.AcceptWorkspaceInvitation(context.Background(), "other@example.com", repository.invitationToken); !errors.Is(err, domain.ErrInvalidWorkspaceInvitation) {
		t.Fatalf("AcceptWorkspaceInvitation() for another email error = %v", err)
	}
}

func TestWorkspaceInvitationIsQueuedEvenWhenMailerIsUnavailable(t *testing.T) {
	repository := &authRepositoryFake{}
	mailer := &authMailerFake{err: errors.New("SMTP down")}
	service := NewAuthService(repository, mailer)

	invited, err := service.AddWorkspaceMemberByEmail(context.Background(), "workspace-1", "owner-1", "new@example.com", "operator")
	if !invited || err != nil || repository.invitationToken == "" {
		t.Fatalf("AddWorkspaceMemberByEmail() = invited %v, error %v", invited, err)
	}
}

func TestWorkspaceInvitationRejectsExpiredToken(t *testing.T) {
	repository := &authRepositoryFake{}
	service := NewAuthService(repository, &authMailerFake{})
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	if _, err := service.AddWorkspaceMemberByEmail(context.Background(), "workspace-1", "owner-1", "expired@example.com", "viewer"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(workspaceInvitationPeriod + time.Second)
	if err := service.AcceptWorkspaceInvitation(context.Background(), "expired@example.com", repository.invitationToken); !errors.Is(err, domain.ErrInvalidWorkspaceInvitation) {
		t.Fatalf("expired invite acceptance error = %v", err)
	}
}

func TestRegisterAndVerifyEmail(t *testing.T) {
	repository := &authRepositoryFake{}
	mailer := &authMailerFake{}
	service := NewAuthService(repository, mailer)

	user, err := service.Register(context.Background(), RegisterInput{
		FirstName: "  Ana ",
		LastName:  " Silva ",
		Email:     "ANA@example.com",
		Password:  "a-long-test-password",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if user.FirstName != "Ana" || user.LastName != "Silva" || user.Email != "ana@example.com" {
		t.Fatalf("Register() user = %+v", user)
	}
	if mailer.verificationToken == "" || bytes.Equal(repository.emailTokenHash, []byte(mailer.verificationToken)) {
		t.Fatal("email verification must send a raw token but persist only its hash")
	}
	if err := service.VerifyEmail(context.Background(), mailer.verificationToken); err != nil {
		t.Fatalf("VerifyEmail() error = %v", err)
	}
	if !repository.user.EmailVerified {
		t.Fatal("VerifyEmail() did not mark the account as verified")
	}
}

func TestRegisterRemovesUserWhenVerificationEmailCannotBeSent(t *testing.T) {
	repository := &authRepositoryFake{}
	mailer := &authMailerFake{err: errors.New("SMTP unavailable")}
	service := NewAuthService(repository, mailer)

	_, err := service.Register(context.Background(), RegisterInput{
		FirstName: "Ana",
		LastName:  "Silva",
		Email:     "ana@example.com",
		Password:  "a-long-test-password",
	})
	if err == nil {
		t.Fatal("Register() expected an email delivery error")
	}
	if !repository.deletedUnverified {
		t.Fatal("Register() left an unusable unverified account behind")
	}
}

func TestLoginRequiresVerifiedEmailAndCreatesSession(t *testing.T) {
	repository := &authRepositoryFake{}
	service := NewAuthService(repository, &authMailerFake{})
	user, err := service.Register(context.Background(), RegisterInput{
		FirstName: "Ana",
		LastName:  "Silva",
		Email:     "ana@example.com",
		Password:  "a-long-test-password",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if _, _, err := service.Login(context.Background(), user.Email, "a-long-test-password"); !errors.Is(err, domain.ErrEmailNotVerified) {
		t.Fatalf("Login() error = %v, want ErrEmailNotVerified", err)
	}
	repository.credentials.User.EmailVerified = true
	repository.user.EmailVerified = true
	loggedIn, token, err := service.Login(context.Background(), user.Email, "a-long-test-password")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if loggedIn.ID != user.ID || token == "" {
		t.Fatalf("Login() = user %+v token %q", loggedIn, token)
	}
	if _, err := service.CurrentUser(context.Background(), token); err != nil {
		t.Fatalf("CurrentUser() error = %v", err)
	}
	if err := service.Logout(context.Background(), token); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if _, err := service.CurrentUser(context.Background(), token); !errors.Is(err, domain.ErrInvalidSession) {
		t.Fatalf("CurrentUser() after logout error = %v, want ErrInvalidSession", err)
	}
}

func TestAuthValidationAndPasswordReset(t *testing.T) {
	tests := []struct {
		name  string
		input RegisterInput
		want  error
	}{
		{
			name:  "invalid email",
			input: RegisterInput{FirstName: "Ana", LastName: "Silva", Email: "not-an-email", Password: "a-long-test-password"},
			want:  domain.ErrInvalidEmail,
		},
		{
			name:  "short password",
			input: RegisterInput{FirstName: "Ana", LastName: "Silva", Email: "ana@example.com", Password: "short"},
			want:  domain.ErrWeakPassword,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := NewAuthService(&authRepositoryFake{}, &authMailerFake{})
			_, err := service.Register(context.Background(), test.input)
			if !errors.Is(err, test.want) {
				t.Fatalf("Register() error = %v, want %v", err, test.want)
			}
		})
	}

	repository := &authRepositoryFake{}
	mailer := &authMailerFake{}
	service := NewAuthService(repository, mailer)
	user, err := service.Register(context.Background(), RegisterInput{
		FirstName: "Ana",
		LastName:  "Silva",
		Email:     "ana@example.com",
		Password:  "a-long-test-password",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	repository.credentials.User.EmailVerified = true
	if err := service.RequestPasswordReset(context.Background(), user.Email); err != nil {
		t.Fatalf("RequestPasswordReset() error = %v", err)
	}
	if mailer.resetToken == "" || bytes.Equal(repository.resetTokenHash, []byte(mailer.resetToken)) {
		t.Fatal("password reset must send a raw token but persist only its hash")
	}
	if err := service.ResetPassword(context.Background(), mailer.resetToken, "another-long-password"); err != nil {
		t.Fatalf("ResetPassword() error = %v", err)
	}
	matches, err := verifyPassword(repository.credentials.PasswordHash, "another-long-password")
	if err != nil {
		t.Fatalf("verify updated password: %v", err)
	}
	if !matches {
		t.Fatal("ResetPassword() did not replace the password hash")
	}
}

func TestRequestPasswordResetDoesNotRevealUnknownAccounts(t *testing.T) {
	service := NewAuthService(&authRepositoryFake{}, &authMailerFake{})
	if err := service.RequestPasswordReset(context.Background(), "missing@example.com"); err != nil {
		t.Fatalf("RequestPasswordReset() error = %v", err)
	}
	if err := service.RequestPasswordReset(context.Background(), "not-an-email"); err != nil {
		t.Fatalf("RequestPasswordReset() for malformed email error = %v", err)
	}
}

func TestRegisterAndLoginWithoutEmailVerification(t *testing.T) {
	repository := &authRepositoryFake{}
	mailer := &authMailerFake{err: errors.New("smtp disabled")}
	service := NewAuthService(repository, mailer).WithEmailVerification(false)

	user, err := service.Register(context.Background(), RegisterInput{
		FirstName: "Ada",
		LastName:  "Lovelace",
		Email:     "ada@example.com",
		Password:  "a-long-test-password",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if !user.EmailVerified || !repository.user.EmailVerified {
		t.Fatal("Register() did not mark user as verified when verification is disabled")
	}
	if mailer.verificationToken != "" {
		t.Fatal("Register() sent verification email even though verification is disabled")
	}

	loggedIn, token, err := service.Login(context.Background(), "ada@example.com", "a-long-test-password")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if loggedIn.ID != user.ID || token == "" {
		t.Fatalf("Login() = %+v token %q", loggedIn, token)
	}
}
