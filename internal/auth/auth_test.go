package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memSessionStore struct {
	mu   sync.Mutex
	sess *Session
}

func (m *memSessionStore) Load() (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneSession(m.sess), nil
}

func (m *memSessionStore) Save(s *Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sess = cloneSession(s)
	return nil
}

func (m *memSessionStore) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sess = nil
	return nil
}

func makeFakeJWT(role string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, _ := json.Marshal(map[string]string{"role": role})
	return hdr + "." + base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func TestConfigValidation(t *testing.T) {
	if err := (Config{}).Validate(); !IsNotConfigured(err) {
		t.Fatalf("empty config err = %v, want CodeNotConfigured", err)
	}
	if err := (Config{SupabaseURL: "http://example.supabase.co", AnonKey: "pub"}).Validate(); !IsNotConfigured(err) {
		t.Fatalf("non-HTTPS remote URL should be rejected, got %v", err)
	}
	if err := (Config{SupabaseURL: "http://127.0.0.1:54321", AnonKey: makeFakeJWT("anon")}).Validate(); err != nil {
		t.Fatalf("localhost HTTP dev URL should be allowed, got %v", err)
	}
	if err := (Config{SupabaseURL: "https://example.supabase.co", AnonKey: makeFakeJWT("service_role")}).Validate(); !IsNotConfigured(err) {
		t.Fatalf("service_role JWT must be rejected, got %v", err)
	}
	if err := (Config{SupabaseURL: "https://example.supabase.co", AnonKey: "sb_secret_abc"}).Validate(); !IsNotConfigured(err) {
		t.Fatalf("sb_secret_ key must be rejected, got %v", err)
	}
}

func TestManagerMissingConfigReturnsClearError(t *testing.T) {
	mgr := NewManager(nil, &memSessionStore{}, DefaultOfflineGrace, nil)
	if _, err := mgr.SignIn(context.Background(), "a@b.com", "secret123"); !IsNotConfigured(err) {
		t.Fatalf("SignIn err = %v, want not_configured", err)
	}
	if err := mgr.EnsureAuthenticated(context.Background()); !IsNotConfigured(err) {
		t.Fatalf("EnsureAuthenticated err = %v, want not_configured", err)
	}
}

func TestSupabaseAuthFlowsWithMockServer(t *testing.T) {
	const testPassword = "SuperSecretPassword!9"
	const testAccess = "access-tok-xyz-123"
	const testRefresh = "refresh-tok-abc-456"
	const newAccess = "access-tok-refreshed"
	const newRefresh = "refresh-tok-refreshed"

	var mu sync.Mutex
	failNetwork := false
	refreshInvalid := false
	userDisabled := false
	resetCalled := false
	logoutCalled := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fn := failNetwork
		ri := refreshInvalid
		ud := userDisabled
		mu.Unlock()

		if fn {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"msg":"upstream unavailable"}`))
			return
		}
		if r.Header.Get("apikey") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"msg":"missing apikey"}`))
			return
		}

		switch r.URL.Path {
		case "/auth/v1/signup":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["email"] == "verify@example.com" {
				// Email confirmation required — no session returned.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"user": map[string]any{
						"id":    "u-verify",
						"email": "verify@example.com",
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  testAccess,
				"refresh_token": testRefresh,
				"token_type":    "bearer",
				"expires_in":    3600,
				"user": map[string]any{
					"id":                 "u-1",
					"email":              body["email"],
					"email_confirmed_at": "2026-01-01T00:00:00Z",
				},
			})

		case "/auth/v1/token":
			grant := r.URL.Query().Get("grant_type")
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if grant == "password" {
				if body["email"] == "user@example.com" && body["password"] == testPassword {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"access_token":  testAccess,
						"refresh_token": testRefresh,
						"token_type":    "bearer",
						"expires_in":    3600,
						"user": map[string]any{
							"id":                 "u-1",
							"email":              "user@example.com",
							"email_confirmed_at": "2026-01-01T00:00:00Z",
						},
					})
					return
				}
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error_code":"invalid_credentials","msg":"Invalid login credentials"}`))
				return
			}
			if grant == "refresh_token" {
				if ri || body["refresh_token"] == "bad-refresh" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error_code":"refresh_token_not_found","msg":"Invalid Refresh Token"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  newAccess,
					"refresh_token": newRefresh,
					"token_type":    "bearer",
					"expires_in":    3600,
					"user": map[string]any{
						"id":                 "u-1",
						"email":              "user@example.com",
						"email_confirmed_at": "2026-01-01T00:00:00Z",
					},
				})
				return
			}

		case "/auth/v1/user":
			if ud {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error_code":"user_banned","msg":"User is banned"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 "u-1",
				"email":              "user@example.com",
				"email_confirmed_at": "2026-01-01T00:00:00Z",
			})

		case "/auth/v1/recover":
			mu.Lock()
			resetCalled = true
			mu.Unlock()
			w.WriteHeader(http.StatusOK)

		case "/auth/v1/logout":
			mu.Lock()
			logoutCalled = true
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	provider, err := NewSupabaseProvider(Config{
		SupabaseURL: srv.URL,
		AnonKey:     makeFakeJWT("anon"),
	}, srv.Client())
	if err != nil {
		t.Fatalf("NewSupabaseProvider: %v", err)
	}

	sessStore := &memSessionStore{}
	var states []State
	mgr := NewManager(provider, sessStore, 24*time.Hour, func(st State) {
		states = append(states, st)
	})
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	mgr.nowFn = func() time.Time { return now }
	provider.nowFn = func() time.Time { return now }
	ctx := context.Background()

	// 1. Signup requiring email verification.
	su, err := mgr.SignUp(ctx, "verify@example.com", testPassword)
	if err != nil || !su.EmailVerificationRequired || su.State.Authenticated {
		t.Fatalf("SignUp verify flow unexpected: %+v err=%v", su, err)
	}

	// 2. Invalid credentials must NOT leak password or token.
	_, err = mgr.SignIn(ctx, "user@example.com", "wrongpass123")
	var ae *Error
	if !errors.As(err, &ae) || ae.Code != CodeInvalidCredentials {
		t.Fatalf("expected invalid_credentials, got %v", err)
	}
	if strings.Contains(err.Error(), "wrongpass123") {
		t.Fatal("password leaked in error message")
	}

	// 3. Valid signin stores session and emits authenticated state.
	st, err := mgr.SignIn(ctx, "user@example.com", testPassword)
	if err != nil || !st.Authenticated || st.User == nil || st.User.Email != "user@example.com" {
		t.Fatalf("SignIn failed: %+v err=%v", st, err)
	}
	if err := mgr.EnsureAuthenticated(ctx); err != nil {
		t.Fatalf("EnsureAuthenticated: %v", err)
	}

	// 4. Advance past access expiry -> EnsureAuthenticated refreshes automatically.
	now = now.Add(2 * time.Hour)
	if err := mgr.EnsureAuthenticated(ctx); err != nil {
		t.Fatalf("EnsureAuthenticated refresh failed: %v", err)
	}
	saved, _ := sessStore.Load()
	if saved == nil || saved.AccessToken != newAccess || saved.RefreshToken != newRefresh {
		t.Fatalf("expected refreshed tokens persisted, got %+v", saved)
	}

	// 5. Network failure within offline grace stays authenticated_offline.
	mu.Lock()
	failNetwork = true
	mu.Unlock()
	rst, err := mgr.RestoreSession(ctx)
	if err != nil || !rst.Authenticated || !rst.Offline || rst.Status != StatusAuthenticatedOffline {
		t.Fatalf("expected authenticated_offline within grace, got %+v err=%v", rst, err)
	}

	// 6. Network failure after offline grace expires -> unauthenticated.
	now = now.Add(48 * time.Hour)
	rst, err = mgr.RestoreSession(ctx)
	if err == nil || rst.Authenticated || rst.Status != StatusUnauthenticated {
		t.Fatalf("expected expired offline grace rejection, got %+v err=%v", rst, err)
	}

	// 7. Invalid refresh token clears stored session immediately.
	mu.Lock()
	failNetwork = false
	refreshInvalid = true
	mu.Unlock()
	_ = sessStore.Save(&Session{
		AccessToken:     "expired",
		RefreshToken:    "bad-refresh",
		ExpiresAt:       now.Add(-time.Hour),
		LastValidatedAt: now,
		User:            User{ID: "u-1", Email: "user@example.com"},
	})
	rst, err = mgr.RestoreSession(ctx)
	if err == nil || rst.Authenticated {
		t.Fatalf("expected invalid refresh failure, got %+v err=%v", rst, err)
	}
	if cleared, _ := sessStore.Load(); cleared != nil {
		t.Fatalf("expected stored session cleared after invalid refresh token")
	}

	// 8. Password reset & account disabled.
	mu.Lock()
	refreshInvalid = false
	userDisabled = true
	mu.Unlock()
	if err := mgr.RequestPasswordReset(ctx, "user@example.com"); err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	mu.Lock()
	if !resetCalled {
		t.Error("expected /auth/v1/recover to be called")
	}
	mu.Unlock()

	// 9. SignOut clears session and calls remote logout.
	_, _ = mgr.SignIn(ctx, "user@example.com", testPassword)
	if _, err := mgr.SignOut(ctx); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if cleared, _ := sessStore.Load(); cleared != nil {
		t.Fatal("expected session cleared after SignOut")
	}
	mu.Lock()
	if !logoutCalled {
		t.Error("expected /auth/v1/logout to be called")
	}
	mu.Unlock()

	if len(states) < 3 {
		t.Errorf("expected state change notifications, got %d", len(states))
	}
}
