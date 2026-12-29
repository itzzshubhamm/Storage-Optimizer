//go:build linux

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
)

// OpenInFileManager opens path (or its parent directory for files) using xdg-open.
func OpenInFileManager(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	target := abs
	if info, err := os.Lstat(abs); err == nil && !info.IsDir() {
		target = filepath.Dir(abs)
	}
	return exec.Command("xdg-open", target).Start()
}
