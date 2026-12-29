//go:build darwin

package platform

import (
	"os/exec"
	"path/filepath"
)

// OpenInFileManager reveals path in macOS Finder.
func OpenInFileManager(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return exec.Command("open", "-R", abs).Start()
}
