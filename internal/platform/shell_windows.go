//go:build windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
)

// OpenInFileManager reveals path in Windows Explorer.
func OpenInFileManager(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return exec.Command("explorer.exe", abs).Start()
	}
	return exec.Command("explorer.exe", "/select,"+abs).Start()
}
