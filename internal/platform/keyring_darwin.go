//go:build darwin

package platform

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// KeyringSet stores a base64-encoded secret in the macOS Keychain via /usr/bin/security.
func KeyringSet(service, key string, secret []byte) error {
	encoded := base64.StdEncoding.EncodeToString(secret)
	cmd := exec.Command("/usr/bin/security", "add-generic-password", "-U", "-s", service, "-a", key, "-w", encoded)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: keychain write failed: %s", ErrKeyringUnavailable, strings.TrimSpace(string(out)))
	}
	return nil
}

// KeyringGet retrieves a secret from the macOS Keychain via /usr/bin/security.
// Returns (nil, nil) when the entry does not exist.
func KeyringGet(service, key string) ([]byte, error) {
	cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", service, "-a", key, "-w")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errText := stderr.String()
		if strings.Contains(errText, "could not be found") || strings.Contains(errText, "SecKeychainSearchCopyNext") {
			return nil, nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 44 {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: keychain read failed: %s", ErrKeyringUnavailable, strings.TrimSpace(errText))
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return nil, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("decode keychain payload: %w", err)
	}
	return decoded, nil
}

// KeyringDelete removes a secret from the macOS Keychain.
func KeyringDelete(service, key string) error {
	cmd := exec.Command("/usr/bin/security", "delete-generic-password", "-s", service, "-a", key)
	if out, err := cmd.CombinedOutput(); err != nil {
		if strings.Contains(string(out), "could not be found") {
			return nil
		}
		return fmt.Errorf("%w: keychain delete failed: %s", ErrKeyringUnavailable, strings.TrimSpace(string(out)))
	}
	return nil
}
