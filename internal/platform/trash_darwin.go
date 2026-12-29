//go:build darwin

package platform

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// MoveToTrash moves path to the macOS Finder Trash via osascript.
// Moving to Trash does not reclaim disk space until Trash is emptied, so
// RecoveredBytesKnown is intentionally false.
func MoveToTrash(path string) (TrashResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return TrashResult{}, err
	}
	escaped := strings.ReplaceAll(abs, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	script := fmt.Sprintf(`tell application "Finder" to delete POSIX file "%s"`, escaped)
	cmd := exec.Command("/usr/bin/osascript", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return TrashResult{}, fmt.Errorf("%w: osascript failed (%v): %s", ErrTrashUnavailable, err, strings.TrimSpace(string(out)))
	}
	return TrashResult{
		MovedToTrash:        true,
		RecoveredBytes:      0,
		RecoveredBytesKnown: false,
	}, nil
}
