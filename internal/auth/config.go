package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// EnvSupabaseURL sets the Supabase project URL (e.g., https://<project>.supabase.co).
	EnvSupabaseURL = "SUPABASE_URL"
	// EnvSupabaseAnonKey sets the public anon key.
	EnvSupabaseAnonKey = "SUPABASE_ANON_KEY"
	// EnvSupabasePublishableKey is an accepted alias for modern Supabase publishable keys.
	EnvSupabasePublishableKey = "SUPABASE_PUBLISHABLE_KEY"

	configDirName  = "StoragePilot"
	configFileName = "auth.json"

	// DefaultOfflineGrace bounds how long a previously validated session remains usable offline
	// when a network failure prevents contacting Supabase.
	DefaultOfflineGrace = 7 * 24 * time.Hour

	// DefaultRefreshSkew triggers proactive access-token refresh before expiry.
	DefaultRefreshSkew = 60 * time.Second
)

// Config holds public client configuration for Supabase Auth.
// Only the project URL and public anon/publishable key are allowed — never a service-role key.
type Config struct {
	SupabaseURL  string        `json:"supabaseUrl"`
	AnonKey      string        `json:"anonKey"`
	OfflineGrace time.Duration `json:"-"`
}

type fileConfig struct {
	SupabaseURL    string `json:"supabaseUrl"`
	AnonKey        string `json:"anonKey"`
	PublishableKey string `json:"publishableKey"`
}

// DefaultConfigPath returns the optional user-level configuration file path.
func DefaultConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, configDirName, configFileName), nil
}

// LoadConfig loads Supabase Auth client config from environment variables first,
// falling back to <UserConfigDir>/StoragePilot/auth.json if present.
// It validates HTTPS and rejects service-role keys.
func LoadConfig() (Config, error) {
	cfg := Config{
		SupabaseURL:  strings.TrimSpace(os.Getenv(EnvSupabaseURL)),
		AnonKey:      strings.TrimSpace(os.Getenv(EnvSupabaseAnonKey)),
		OfflineGrace: DefaultOfflineGrace,
	}
	if cfg.AnonKey == "" {
		cfg.AnonKey = strings.TrimSpace(os.Getenv(EnvSupabasePublishableKey))
	}

	if cfg.SupabaseURL == "" || cfg.AnonKey == "" {
		if path, err := DefaultConfigPath(); err == nil {
			if raw, err := os.ReadFile(path); err == nil {
				var fc fileConfig
				if jsonErr := json.Unmarshal(raw, &fc); jsonErr == nil {
					if cfg.SupabaseURL == "" {
						cfg.SupabaseURL = strings.TrimSpace(fc.SupabaseURL)
					}
					if cfg.AnonKey == "" {
						cfg.AnonKey = strings.TrimSpace(fc.AnonKey)
						if cfg.AnonKey == "" {
							cfg.AnonKey = strings.TrimSpace(fc.PublishableKey)
						}
					}
				}
			}
		}
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks that URL and public key are present, safe, and not a service-role secret.
func (c Config) Validate() error {
	rawURL := strings.TrimSpace(c.SupabaseURL)
	key := strings.TrimSpace(c.AnonKey)
	if rawURL == "" || key == "" {
		return newAuthError(CodeNotConfigured, "Supabase URL and public anon/publishable key must be configured via SUPABASE_URL and SUPABASE_ANON_KEY (or auth.json)", nil)
	}

	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return newAuthError(CodeNotConfigured, "Supabase URL is invalid", err)
	}

	host := strings.ToLower(u.Hostname())
	isLocal := host == "localhost" || host == "127.0.0.1"
	if u.Scheme != "https" && !(u.Scheme == "http" && isLocal) {
		return newAuthError(CodeNotConfigured, "Supabase URL must use HTTPS", nil)
	}

	if isServiceRoleKey(key) {
		return newAuthError(CodeNotConfigured, "Refusing to use a Supabase service_role key in the desktop client; supply the public anon/publishable key instead", nil)
	}
	return nil
}

// isServiceRoleKey detects Supabase secret/service_role keys by prefix or JWT payload role.
func isServiceRoleKey(key string) bool {
	if strings.HasPrefix(key, "sb_secret_") {
		return true
	}
	parts := strings.Split(key, ".")
	if len(parts) != 3 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return false
	}
	return strings.EqualFold(claims.Role, "service_role")
}

// IsNotConfigured returns true if err represents missing or invalid Supabase config.
func IsNotConfigured(err error) bool {
	var ae *Error
	return errors.As(err, &ae) && ae.Code == CodeNotConfigured
}

// ensure fmt is used if needed
var _ = fmt.Sprintf
