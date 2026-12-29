package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Error codes returned by the authentication subsystem.
const (
	CodeNotConfigured       = "not_configured"
	CodeUnauthenticated     = "unauthenticated"
	CodeInvalidCredentials  = "invalid_credentials"
	CodeEmailNotConfirmed   = "email_not_confirmed"
	CodeAccountDisabled     = "account_disabled"
	CodeSessionExpired      = "session_expired"
	CodeInvalidRefreshToken = "invalid_refresh_token"
	CodeRateLimited         = "rate_limited"
	CodeNetworkError        = "network_error"
	CodeInvalidInput        = "invalid_input"
	CodeKeyringError        = "keyring_error"
	CodeProviderError       = "provider_error"
)

// Error is a structured authentication error that never exposes passwords or tokens.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("auth[%s]: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func newAuthError(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

// ErrUnauthenticated is returned when a protected backend operation is invoked without a valid session.
var ErrUnauthenticated = newAuthError(CodeUnauthenticated, "authentication required", nil)

// Status describes the current authentication state.
type Status string

const (
	StatusUnauthenticated       Status = "unauthenticated"
	StatusAuthenticated         Status = "authenticated"
	StatusAuthenticatedOffline  Status = "authenticated_offline"
	StatusEmailVerificationWait Status = "email_verification_required"
)

// User holds public user profile information returned by Supabase Auth.
type User struct {
	ID               string `json:"id"`
	Email            string `json:"email"`
	EmailConfirmedAt string `json:"emailConfirmedAt,omitempty"`
	EmailVerified    bool   `json:"emailVerified"`
}

// Session represents an authenticated session persisted securely in the OS keyring.
// It is never serialized to SQLite, plaintext config files, or logs.
type Session struct {
	AccessToken     string    `json:"accessToken"`
	RefreshToken    string    `json:"refreshToken"`
	TokenType       string    `json:"tokenType,omitempty"`
	ExpiresAt       time.Time `json:"expiresAt"`
	LastValidatedAt time.Time `json:"lastValidatedAt"`
	User            User      `json:"user"`
}

// State is the safe, frontend-facing authentication snapshot (contains NO raw tokens).
type State struct {
	Status        Status    `json:"status"`
	Authenticated bool      `json:"authenticated"`
	Offline       bool      `json:"offline"`
	Configured    bool      `json:"configured"`
	User          *User     `json:"user,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt,omitempty"`
	Message       string    `json:"message,omitempty"`
}

// SignUpResult reports the outcome of account registration.
// When email confirmation is required by Supabase, Session is nil and
// EmailVerificationRequired is true.
type SignUpResult struct {
	User                      User  `json:"user"`
	EmailVerificationRequired bool  `json:"emailVerificationRequired"`
	State                     State `json:"state"`
}

// Provider defines the authentication provider contract.
type Provider interface {
	SignUp(ctx context.Context, email, password string) (User, *Session, error)
	SignIn(ctx context.Context, email, password string) (*Session, error)
	Refresh(ctx context.Context, refreshToken string) (*Session, error)
	GetUser(ctx context.Context, accessToken string) (User, error)
	SignOut(ctx context.Context, accessToken string) error
	RequestPasswordReset(ctx context.Context, email string) error
}

// SessionStore persists and clears session tokens securely.
type SessionStore interface {
	Load() (*Session, error)
	Save(s *Session) error
	Clear() error
}

// IsNetworkError reports whether err is a transient connectivity error.
func IsNetworkError(err error) bool {
	var ae *Error
	return errors.As(err, &ae) && ae.Code == CodeNetworkError
}
