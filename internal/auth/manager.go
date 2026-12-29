package auth

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Manager coordinates authentication lifecycle, secure session persistence,
// proactive token refresh, offline grace policy, and state-change notifications.
type Manager struct {
	mu            sync.Mutex
	provider      Provider
	store         SessionStore
	configured    bool
	offlineGrace  time.Duration
	refreshSkew   time.Duration
	nowFn         func() time.Time
	session       *Session
	state         State
	onStateChange func(State)
}

// NewManager creates an auth Manager.
// Passing nil provider marks the manager unconfigured (returning CodeNotConfigured cleanly).
func NewManager(provider Provider, store SessionStore, offlineGrace time.Duration, onStateChange func(State)) *Manager {
	if offlineGrace <= 0 {
		offlineGrace = DefaultOfflineGrace
	}
	configured := provider != nil
	return &Manager{
		provider:      provider,
		store:         store,
		configured:    configured,
		offlineGrace:  offlineGrace,
		refreshSkew:   DefaultRefreshSkew,
		nowFn:         time.Now,
		onStateChange: onStateChange,
		state: State{
			Status:        StatusUnauthenticated,
			Authenticated: false,
			Configured:    configured,
		},
	}
}

// GetState returns the current safe authentication state (never includes tokens).
func (m *Manager) GetState() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// SignUp registers a new email/password account via the configured provider.
func (m *Manager) SignUp(ctx context.Context, email, password string) (SignUpResult, error) {
	email = strings.TrimSpace(email)
	if err := validateEmailPassword(email, password); err != nil {
		return SignUpResult{}, err
	}
	provider, err := m.requireProvider()
	if err != nil {
		return SignUpResult{}, err
	}

	user, sess, err := provider.SignUp(ctx, email, password)
	if err != nil {
		return SignUpResult{}, err
	}

	if sess == nil {
		st := State{
			Status:        StatusEmailVerificationWait,
			Authenticated: false,
			Configured:    true,
			User:          &user,
			Message:       "Verification email sent. Please verify your email before signing in.",
		}
		m.setState(nil, st)
		return SignUpResult{
			User:                      user,
			EmailVerificationRequired: true,
			State:                     st,
		}, nil
	}

	if err := m.persistSession(sess); err != nil {
		return SignUpResult{}, err
	}
	u := sess.User
	st := State{
		Status:        StatusAuthenticated,
		Authenticated: true,
		Configured:    true,
		User:          &u,
		ExpiresAt:     sess.ExpiresAt,
	}
	m.setState(sess, st)
	return SignUpResult{
		User:                      u,
		EmailVerificationRequired: !u.EmailVerified,
		State:                     st,
	}, nil
}

// SignIn authenticates a user with email and password and persists the session in the OS keyring.
func (m *Manager) SignIn(ctx context.Context, email, password string) (State, error) {
	email = strings.TrimSpace(email)
	if err := validateEmailPassword(email, password); err != nil {
		return State{}, err
	}
	provider, err := m.requireProvider()
	if err != nil {
		return State{}, err
	}

	sess, err := provider.SignIn(ctx, email, password)
	if err != nil {
		return State{}, err
	}

	if err := m.persistSession(sess); err != nil {
		return State{}, err
	}

	u := sess.User
	st := State{
		Status:        StatusAuthenticated,
		Authenticated: true,
		Configured:    true,
		User:          &u,
		ExpiresAt:     sess.ExpiresAt,
	}
	m.setState(sess, st)
	return st, nil
}

// SignOut revokes the remote session (best-effort if offline) and wipes the local OS keyring entry.
// Local SQLite filesystem indexes are intentionally preserved.
func (m *Manager) SignOut(ctx context.Context) (State, error) {
	m.mu.Lock()
	provider := m.provider
	store := m.store
	var accessToken string
	if m.session != nil {
		accessToken = m.session.AccessToken
	}
	m.mu.Unlock()

	if provider != nil && accessToken != "" {
		_ = provider.SignOut(ctx, accessToken)
	}
	var clearErr error
	if store != nil {
		clearErr = store.Clear()
	}

	st := State{
		Status:        StatusUnauthenticated,
		Authenticated: false,
		Configured:    m.configured,
	}
	m.setState(nil, st)
	return st, clearErr
}

// RestoreSession loads the session from the OS keyring, refreshes/validates it with Supabase,
// and applies the bounded offline grace policy on transient network failures.
func (m *Manager) RestoreSession(ctx context.Context) (State, error) {
	provider, err := m.requireProvider()
	if err != nil {
		st := State{
			Status:        StatusUnauthenticated,
			Authenticated: false,
			Configured:    false,
			Message:       err.Error(),
		}
		m.setState(nil, st)
		return st, err
	}

	m.mu.Lock()
	store := m.store
	m.mu.Unlock()
	if store == nil {
		return m.GetState(), nil
	}

	sess, err := store.Load()
	if err != nil {
		st := State{
			Status:        StatusUnauthenticated,
			Authenticated: false,
			Configured:    true,
			Message:       err.Error(),
		}
		m.setState(nil, st)
		return st, err
	}
	if sess == nil || sess.RefreshToken == "" {
		st := State{
			Status:        StatusUnauthenticated,
			Authenticated: false,
			Configured:    true,
		}
		m.setState(nil, st)
		return st, nil
	}

	return m.validateOrRefresh(ctx, provider, sess)
}

// EnsureAuthenticated enforces the authentication gate on protected backend operations.
// It proactively refreshes tokens near expiry and enforces the offline grace bound.
func (m *Manager) EnsureAuthenticated(ctx context.Context) error {
	m.mu.Lock()
	configured := m.configured
	provider := m.provider
	sess := cloneSession(m.session)
	now := m.nowFn().UTC()
	skew := m.refreshSkew
	m.mu.Unlock()

	if !configured || provider == nil {
		return newAuthError(CodeNotConfigured, "authentication provider is not configured", nil)
	}
	if sess == nil {
		return ErrUnauthenticated
	}

	if now.Add(skew).Before(sess.ExpiresAt) {
		return nil
	}

	st, err := m.validateOrRefresh(ctx, provider, sess)
	if err != nil {
		return err
	}
	if !st.Authenticated {
		return ErrUnauthenticated
	}
	return nil
}

// RequestPasswordReset triggers a Supabase password recovery email for email.
func (m *Manager) RequestPasswordReset(ctx context.Context, email string) error {
	email = strings.TrimSpace(email)
	if email == "" || !strings.Contains(email, "@") {
		return newAuthError(CodeInvalidInput, "valid email address is required", nil)
	}
	provider, err := m.requireProvider()
	if err != nil {
		return err
	}
	return provider.RequestPasswordReset(ctx, email)
}

func (m *Manager) validateOrRefresh(ctx context.Context, provider Provider, sess *Session) (State, error) {
	now := m.nowFn().UTC()

	// If access token has time left, verify user status remotely (catches disabled/deleted accounts).
	if now.Add(m.refreshSkew).Before(sess.ExpiresAt) {
		user, err := provider.GetUser(ctx, sess.AccessToken)
		if err == nil {
			updated := *sess
			updated.User = user
			updated.LastValidatedAt = now
			_ = m.persistSession(&updated)
			st := State{
				Status:        StatusAuthenticated,
				Authenticated: true,
				Configured:    true,
				User:          &user,
				ExpiresAt:     updated.ExpiresAt,
			}
			m.setState(&updated, st)
			return st, nil
		}
		if IsNetworkError(err) {
			return m.handleOfflineFallback(sess, now)
		}
		// Any non-network error (disabled/deleted/expired token) triggers refresh attempt or sign-out.
	}

	refreshed, err := provider.Refresh(ctx, sess.RefreshToken)
	if err != nil {
		if IsNetworkError(err) {
			return m.handleOfflineFallback(sess, now)
		}
		// Invalid/revoked refresh token or disabled/deleted account — clear local session immediately.
		m.clearStoredSession()
		st := State{
			Status:        StatusUnauthenticated,
			Authenticated: false,
			Configured:    true,
			Message:       err.Error(),
		}
		m.setState(nil, st)
		return st, err
	}

	if refreshed.User.ID == "" {
		refreshed.User = sess.User
	}
	refreshed.LastValidatedAt = now
	if err := m.persistSession(refreshed); err != nil {
		return State{}, err
	}
	u := refreshed.User
	st := State{
		Status:        StatusAuthenticated,
		Authenticated: true,
		Configured:    true,
		User:          &u,
		ExpiresAt:     refreshed.ExpiresAt,
	}
	m.setState(refreshed, st)
	return st, nil
}

func (m *Manager) handleOfflineFallback(sess *Session, now time.Time) (State, error) {
	if !sess.LastValidatedAt.IsZero() && now.Sub(sess.LastValidatedAt) <= m.offlineGrace {
		u := sess.User
		st := State{
			Status:        StatusAuthenticatedOffline,
			Authenticated: true,
			Offline:       true,
			Configured:    true,
			User:          &u,
			ExpiresAt:     sess.ExpiresAt,
			Message:       "Offline mode: using previously validated session within grace period.",
		}
		m.setState(sess, st)
		return st, nil
	}

	// Offline grace window expired — require online re-authentication.
	st := State{
		Status:        StatusUnauthenticated,
		Authenticated: false,
		Offline:       true,
		Configured:    true,
		Message:       "Offline session grace period has expired. Please reconnect and sign in.",
	}
	m.setState(nil, st)
	return st, newAuthError(CodeSessionExpired, st.Message, nil)
}

func (m *Manager) requireProvider() (Provider, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.configured || m.provider == nil {
		return nil, newAuthError(CodeNotConfigured, "Supabase URL and public anon/publishable key must be configured via SUPABASE_URL and SUPABASE_ANON_KEY (or auth.json)", nil)
	}
	return m.provider, nil
}

func (m *Manager) persistSession(sess *Session) error {
	m.mu.Lock()
	store := m.store
	m.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.Save(sess)
}

func (m *Manager) clearStoredSession() {
	m.mu.Lock()
	store := m.store
	m.mu.Unlock()
	if store != nil {
		_ = store.Clear()
	}
}

func (m *Manager) setState(sess *Session, st State) {
	m.mu.Lock()
	m.session = cloneSession(sess)
	m.state = st
	cb := m.onStateChange
	m.mu.Unlock()

	if cb != nil {
		cb(st)
	}
}

func cloneSession(s *Session) *Session {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

func validateEmailPassword(email, password string) error {
	if email == "" || !strings.Contains(email, "@") {
		return newAuthError(CodeInvalidInput, "valid email address is required", nil)
	}
	if len(password) < 6 {
		return newAuthError(CodeInvalidInput, "password must be at least 6 characters", nil)
	}
	return nil
}
