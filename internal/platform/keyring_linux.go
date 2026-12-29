//go:build linux

package platform

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os/exec"
	"strings"
)

// KeyringSet stores a base64-encoded secret via FreeDesktop Secret Service (secret-tool).
// It never falls back to plaintext disk storage.
func KeyringSet(service, key string, secret []byte) error {
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return fmt.Errorf("%w: secret-tool not found on PATH", ErrKeyringUnavailable)
	}
	encoded := base64.StdEncoding.EncodeToString(secret)
	cmd := exec.Command("secret-tool", "store", "--label="+service, "service", service, "account", key)
	cmd.Stdin = strings.NewReader(encoded)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: secret-tool store failed: %s", ErrKeyringUnavailable, strings.TrimSpace(string(out)))
	}
	return nil
}

// KeyringGet retrieves a secret via FreeDesktop Secret Service (secret-tool).
// Returns (nil, nil) if the entry is not present.
func KeyringGet(service, key string) ([]byte, error) {
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return nil, fmt.Errorf("%w: secret-tool not found on PATH", ErrKeyringUnavailable)
	}
	cmd := exec.Command("secret-tool", "lookup", "service", service, "account", key)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stdout.Len() == 0 && stderr.Len() == 0 {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: secret-tool lookup failed: %s", ErrKeyringUnavailable, strings.TrimSpace(stderr.String()))
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("decode keyring payload: %w", err)
	}
	return decoded, nil
}

// KeyringDelete removes a secret via FreeDesktop Secret Service (secret-tool).
func KeyringDelete(service, key string) error {
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return fmt.Errorf("%w: secret-tool not found on PATH", ErrKeyringUnavailable)
	}
	cmd := exec.Command("secret-tool", "clear", "service", service, "account", key)
	_ = cmd.Run()
	return nil
}
