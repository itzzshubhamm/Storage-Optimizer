package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultHTTPTimeout = 15 * time.Second

// SupabaseProvider implements Provider using the Supabase Auth (GoTrue) HTTPS API.
// It never logs passwords, access tokens, or refresh tokens.
type SupabaseProvider struct {
	baseURL    string
	anonKey    string
	httpClient *http.Client
	nowFn      func() time.Time
}

// NewSupabaseProvider constructs a validated Supabase Auth client.
// If httpClient is nil, a default client with a 15s timeout is used.
func NewSupabaseProvider(cfg Config, httpClient *http.Client) (*SupabaseProvider, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &SupabaseProvider{
		baseURL:    strings.TrimRight(strings.TrimSpace(cfg.SupabaseURL), "/"),
		anonKey:    strings.TrimSpace(cfg.AnonKey),
		httpClient: httpClient,
		nowFn:      time.Now,
	}, nil
}

type supaUser struct {
	ID               string `json:"id"`
	Email            string `json:"email"`
	EmailConfirmedAt string `json:"email_confirmed_at"`
	ConfirmedAt      string `json:"confirmed_at"`
}

func (u supaUser) toUser() User {
	confirmedAt := u.EmailConfirmedAt
	if confirmedAt == "" {
		confirmedAt = u.ConfirmedAt
	}
	return User{
		ID:               u.ID,
		Email:            u.Email,
		EmailConfirmedAt: confirmedAt,
		EmailVerified:    confirmedAt != "",
	}
}

type supaTokenResponse struct {
	AccessToken  string   `json:"access_token"`
	RefreshToken string   `json:"refresh_token"`
	TokenType    string   `json:"token_type"`
	ExpiresIn    int64    `json:"expires_in"`
	ExpiresAt    int64    `json:"expires_at"`
	User         supaUser `json:"user"`
}

type supaSignUpResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int64     `json:"expires_in"`
	ExpiresAt    int64     `json:"expires_at"`
	User         *supaUser `json:"user"`
	// Older GoTrue responses return user fields directly at top level.
	ID               string `json:"id"`
	Email            string `json:"email"`
	EmailConfirmedAt string `json:"email_confirmed_at"`
}

type supaErrorBody struct {
	Error            string `json:"error"`
	ErrorCode        string `json:"error_code"`
	ErrorDescription string `json:"error_description"`
	Message          string `json:"msg"`
	MessageAlt       string `json:"message"`
}

// SignUp registers a new user account with email and password.
func (p *SupabaseProvider) SignUp(ctx context.Context, email, password string) (User, *Session, error) {
	body := map[string]string{
		"email":    strings.TrimSpace(email),
		"password": password,
	}
	var resp supaSignUpResponse
	if err := p.doJSON(ctx, http.MethodPost, "/auth/v1/signup", "", body, &resp); err != nil {
		return User{}, nil, err
	}

	var u User
	if resp.User != nil {
		u = resp.User.toUser()
	} else {
		u = supaUser{ID: resp.ID, Email: resp.Email, EmailConfirmedAt: resp.EmailConfirmedAt}.toUser()
	}

	if resp.AccessToken == "" {
		// Email verification is enabled on the project; no session issued yet.
		return u, nil, nil
	}

	now := p.nowFn().UTC()
	sess := &Session{
		AccessToken:     resp.AccessToken,
		RefreshToken:    resp.RefreshToken,
		TokenType:       resp.TokenType,
		ExpiresAt:       computeExpiry(now, resp.ExpiresIn, resp.ExpiresAt),
		LastValidatedAt: now,
		User:            u,
	}
	return u, sess, nil
}

// SignIn authenticates a user with email and password.
func (p *SupabaseProvider) SignIn(ctx context.Context, email, password string) (*Session, error) {
	body := map[string]string{
		"email":    strings.TrimSpace(email),
		"password": password,
	}
	var resp supaTokenResponse
	if err := p.doJSON(ctx, http.MethodPost, "/auth/v1/token?grant_type=password", "", body, &resp); err != nil {
		return nil, err
	}
	if resp.AccessToken == "" {
		return nil, newAuthError(CodeProviderError, "authentication response missing access token", nil)
	}
	now := p.nowFn().UTC()
	return &Session{
		AccessToken:     resp.AccessToken,
		RefreshToken:    resp.RefreshToken,
		TokenType:       resp.TokenType,
		ExpiresAt:       computeExpiry(now, resp.ExpiresIn, resp.ExpiresAt),
		LastValidatedAt: now,
		User:            resp.User.toUser(),
	}, nil
}

// Refresh exchanges a refresh token for a new access/refresh token pair.
func (p *SupabaseProvider) Refresh(ctx context.Context, refreshToken string) (*Session, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, newAuthError(CodeInvalidRefreshToken, "missing refresh token", nil)
	}
	body := map[string]string{
		"refresh_token": refreshToken,
	}
	var resp supaTokenResponse
	if err := p.doJSON(ctx, http.MethodPost, "/auth/v1/token?grant_type=refresh_token", "", body, &resp); err != nil {
		var ae *Error
		if errors.As(err, &ae) && (ae.Code == CodeInvalidCredentials || ae.Code == CodeSessionExpired) {
			return nil, newAuthError(CodeInvalidRefreshToken, ae.Message, ae)
		}
		return nil, err
	}
	if resp.AccessToken == "" {
		return nil, newAuthError(CodeInvalidRefreshToken, "refresh response missing access token", nil)
	}
	now := p.nowFn().UTC()
	return &Session{
		AccessToken:     resp.AccessToken,
		RefreshToken:    resp.RefreshToken,
		TokenType:       resp.TokenType,
		ExpiresAt:       computeExpiry(now, resp.ExpiresIn, resp.ExpiresAt),
		LastValidatedAt: now,
		User:            resp.User.toUser(),
	}, nil
}

// GetUser retrieves the currently authenticated user profile from Supabase Auth.
func (p *SupabaseProvider) GetUser(ctx context.Context, accessToken string) (User, error) {
	if strings.TrimSpace(accessToken) == "" {
		return User{}, newAuthError(CodeUnauthenticated, "missing access token", nil)
	}
	var resp supaUser
	if err := p.doJSON(ctx, http.MethodGet, "/auth/v1/user", accessToken, nil, &resp); err != nil {
		return User{}, err
	}
	return resp.toUser(), nil
}

// SignOut revokes the current session at Supabase Auth.
func (p *SupabaseProvider) SignOut(ctx context.Context, accessToken string) error {
	if strings.TrimSpace(accessToken) == "" {
		return nil
	}
	return p.doJSON(ctx, http.MethodPost, "/auth/v1/logout", accessToken, nil, nil)
}

// RequestPasswordReset triggers a Supabase password recovery email.
func (p *SupabaseProvider) RequestPasswordReset(ctx context.Context, email string) error {
	body := map[string]string{
		"email": strings.TrimSpace(email),
	}
	return p.doJSON(ctx, http.MethodPost, "/auth/v1/recover", "", body, nil)
}

func (p *SupabaseProvider) doJSON(ctx context.Context, method, path, accessToken string, payload any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}

	var reqBody io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return newAuthError(CodeInvalidInput, "failed to encode auth request", err)
		}
		reqBody = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, reqBody)
	if err != nil {
		return newAuthError(CodeProviderError, "failed to build auth request", err)
	}
	req.Header.Set("apikey", p.anonKey)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return newAuthError(CodeNetworkError, "unable to reach authentication service", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return newAuthError(CodeNetworkError, "failed to read authentication response", err)
	}

	if resp.StatusCode >= 400 {
		return classifySupabaseError(resp.StatusCode, respBytes)
	}

	if out != nil && len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return newAuthError(CodeProviderError, "invalid response from authentication service", err)
		}
	}
	return nil
}

func classifySupabaseError(status int, body []byte) *Error {
	var eb supaErrorBody
	_ = json.Unmarshal(body, &eb)

	msg := firstNonEmpty(eb.Message, eb.MessageAlt, eb.ErrorDescription, eb.Error)
	if msg == "" {
		msg = fmt.Sprintf("authentication request failed (HTTP %d)", status)
	}
	codeLower := strings.ToLower(eb.ErrorCode)
	msgLower := strings.ToLower(msg)

	switch {
	case status == http.StatusTooManyRequests || codeLower == "over_request_rate_limit":
		return newAuthError(CodeRateLimited, msg, nil)
	case codeLower == "email_not_confirmed" || strings.Contains(msgLower, "email not confirmed"):
		return newAuthError(CodeEmailNotConfirmed, msg, nil)
	case codeLower == "user_banned" || strings.Contains(msgLower, "banned") || strings.Contains(msgLower, "disabled"):
		return newAuthError(CodeAccountDisabled, msg, nil)
	case codeLower == "refresh_token_not_found" || codeLower == "refresh_token_already_used" ||
		strings.Contains(msgLower, "invalid refresh token") || strings.Contains(msgLower, "refresh token"):
		return newAuthError(CodeInvalidRefreshToken, msg, nil)
	case codeLower == "invalid_credentials" || strings.Contains(msgLower, "invalid login credentials"):
		return newAuthError(CodeInvalidCredentials, msg, nil)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		if strings.Contains(msgLower, "user from sub claim") || strings.Contains(msgLower, "user not found") {
			return newAuthError(CodeAccountDisabled, msg, nil)
		}
		if strings.Contains(msgLower, "expired") || strings.Contains(msgLower, "jwt") {
			return newAuthError(CodeSessionExpired, msg, nil)
		}
		return newAuthError(CodeInvalidCredentials, msg, nil)
	case status >= 500:
		return newAuthError(CodeNetworkError, msg, nil)
	default:
		return newAuthError(CodeProviderError, msg, nil)
	}
}

func computeExpiry(now time.Time, expiresIn, expiresAt int64) time.Time {
	if expiresAt > 0 {
		return time.Unix(expiresAt, 0).UTC()
	}
	if expiresIn > 0 {
		return now.Add(time.Duration(expiresIn) * time.Second).UTC()
	}
	return now.Add(time.Hour).UTC()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
