package domain

import (
	"errors"
	"time"
)

var (
	ErrEmailTaken         = errors.New("email is already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrEmailNotVerified   = errors.New("email address is not verified")
	ErrInvalidEmail       = errors.New("invalid email address")
	ErrInvalidName        = errors.New("first and last name are required")
	ErrWeakPassword       = errors.New("password does not meet the minimum length")
	ErrInvalidSession     = errors.New("invalid or expired session")
	ErrInvalidEmailToken  = errors.New("invalid or expired email verification token")
	ErrInvalidResetToken  = errors.New("invalid or expired password reset token")
	ErrUserNotFound       = errors.New("user not found")
)

type User struct {
	ID            string
	WorkspaceID   string
	FirstName     string
	LastName      string
	Email         string
	EmailVerified bool
	CreatedAt     time.Time
}

type Credentials struct {
	User         User
	PasswordHash string
}
