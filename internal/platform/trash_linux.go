//go:build linux

package platform

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MoveToTrash moves path to the FreeDesktop Trash directory (~/.local/share/Trash).
// It never falls back to permanent deletion if renaming fails (e.g., cross-device move).
func MoveToTrash(path string) (TrashResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return TrashResult{}, err
	}

	trashRoot, err := linuxTrashDir()
	if err != nil {
		return TrashResult{}, fmt.Errorf("%w: %v", ErrTrashUnavailable, err)
	}
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return TrashResult{}, fmt.Errorf("%w: mkdir files: %v", ErrTrashUnavailable, err)
	}
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		return TrashResult{}, fmt.Errorf("%w: mkdir info: %v", ErrTrashUnavailable, err)
	}

	base := filepath.Base(abs)
	destName := base
	destPath := filepath.Join(filesDir, destName)
	infoPath := filepath.Join(infoDir, destName+".trashinfo")
	if _, err := os.Lstat(destPath); err == nil {
		var rnd [4]byte
		_, _ = rand.Read(rnd[:])
		destName = fmt.Sprintf("%s.%s", base, hex.EncodeToString(rnd[:]))
		destPath = filepath.Join(filesDir, destName)
		infoPath = filepath.Join(infoDir, destName+".trashinfo")
	}

	encoded := encodeTrashPath(abs)
	delDate := time.Now().Format("2006-01-02T15:04:05")
	infoContent := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", encoded, delDate)
	if err := os.WriteFile(infoPath, []byte(infoContent), 0o600); err != nil {
		return TrashResult{}, fmt.Errorf("%w: write trashinfo: %v", ErrTrashUnavailable, err)
	}

	if err := os.Rename(abs, destPath); err != nil {
		_ = os.Remove(infoPath)
		return TrashResult{}, fmt.Errorf("%w: move to trash failed (cross-device or permission error): %v", ErrTrashUnavailable, err)
	}

	return TrashResult{
		MovedToTrash:        true,
		RecoveredBytes:      0,
		RecoveredBytesKnown: false,
	}, nil
}

func linuxTrashDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "Trash"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "Trash"), nil
}

func encodeTrashPath(abs string) string {
	parts := strings.Split(abs, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
