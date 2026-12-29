package auth

import (
	"encoding/json"
	"fmt"

	"storage-pilot/internal/platform"
)

const (
	keyringService = "StoragePilot"
	keyringAccount = "supabase-session"
)

// KeyringSessionStore persists Session tokens strictly inside the OS credential store
// (Windows Credential Manager, macOS Keychain, or Linux Secret Service).
type KeyringSessionStore struct {
	service string
	account string
}

// NewKeyringSessionStore returns a SessionStore backed by the native OS keyring.
func NewKeyringSessionStore() *KeyringSessionStore {
	return &KeyringSessionStore{
		service: keyringService,
		account: keyringAccount,
	}
}

// Load retrieves and decodes the persisted Session, or (nil, nil) if none exists.
func (k *KeyringSessionStore) Load() (*Session, error) {
	raw, err := platform.KeyringGet(k.service, k.account)
	if err != nil {
		return nil, newAuthError(CodeKeyringError, "failed to read session from OS credential store", err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var sess Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		// Corrupted session entry — clear it defensively without leaking contents.
		_ = platform.KeyringDelete(k.service, k.account)
		return nil, newAuthError(CodeKeyringError, "stored session payload was invalid and has been cleared", err)
	}
	return &sess, nil
}

// Save encodes and stores the Session inside the OS keyring.
func (k *KeyringSessionStore) Save(s *Session) error {
	if s == nil {
		return k.Clear()
	}
	// Keep the stored blob minimal so it comfortably fits OS keyring size limits.
	compact := Session{
		AccessToken:     s.AccessToken,
		RefreshToken:    s.RefreshToken,
		TokenType:       s.TokenType,
		ExpiresAt:       s.ExpiresAt,
		LastValidatedAt: s.LastValidatedAt,
		User: User{
			ID:               s.User.ID,
			Email:            s.User.Email,
			EmailConfirmedAt: s.User.EmailConfirmedAt,
			EmailVerified:    s.User.EmailVerified,
		},
	}
	raw, err := json.Marshal(&compact)
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}
	if err := platform.KeyringSet(k.service, k.account, raw); err != nil {
		return newAuthError(CodeKeyringError, "failed to save session in OS credential store", err)
	}
	return nil
}

// Clear removes the stored Session from the OS keyring.
func (k *KeyringSessionStore) Clear() error {
	if err := platform.KeyringDelete(k.service, k.account); err != nil {
		return newAuthError(CodeKeyringError, "failed to clear session from OS credential store", err)
	}
	return nil
}
