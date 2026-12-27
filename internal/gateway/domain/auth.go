package domain

import (
	"errors"
	"time"
)

var (
	ErrEmailTaken                 = errors.New("email is already registered")
	ErrInvalidCredentials         = errors.New("invalid email or password")
	ErrEmailNotVerified           = errors.New("email address is not verified")
	ErrInvalidEmail               = errors.New("invalid email address")
	ErrInvalidName                = errors.New("first and last name are required")
	ErrWeakPassword               = errors.New("password does not meet the minimum length")
	ErrInvalidSession             = errors.New("invalid or expired session")
	ErrInvalidEmailToken          = errors.New("invalid or expired email verification token")
	ErrInvalidResetToken          = errors.New("invalid or expired password reset token")
	ErrUserNotFound               = errors.New("user not found")
	ErrWorkspaceOwnerRole         = errors.New("workspace owner role cannot be changed here")
	ErrInvalidWorkspaceInvitation = errors.New("invalid or expired workspace invitation")
	ErrWorkspaceInviteeNotReady   = errors.New("invited account must be registered and email verified")
	ErrMailDelivery               = errors.New("authentication email delivery failed")
)

type User struct {
	ID            string
	WorkspaceID   string
	Role          string
	FirstName     string
	LastName      string
	Email         string
	EmailVerified bool
	CreatedAt     time.Time
}

type WorkspaceMember struct {
	UserID    string
	FirstName string
	LastName  string
	Email     string
	Role      string
	CreatedAt time.Time
}

type WorkspaceInvitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Credentials struct {
	User         User
	PasswordHash string
}
