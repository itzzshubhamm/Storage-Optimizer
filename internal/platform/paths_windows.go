//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// ProtectedPaths returns critical Windows directories that cleanup must never modify or delete.
func ProtectedPaths() []string {
	var paths []string
	add := func(p string) {
		if strings.TrimSpace(p) != "" {
			paths = append(paths, filepath.Clean(p))
		}
	}
	winDir := os.Getenv("SystemRoot")
	if winDir == "" {
		winDir = os.Getenv("WINDIR")
	}
	if winDir == "" {
		winDir = `C:\Windows`
	}
	add(winDir)
	add(os.Getenv("ProgramFiles"))
	add(os.Getenv("ProgramFiles(x86)"))
	add(os.Getenv("ProgramW6432"))
	add(os.Getenv("ProgramData"))
	add(`C:\Recovery`)
	add(`C:\System Volume Information`)
	add(`C:\Boot`)
	add(`C:\EFI`)
	add(`C:\$Recycle.Bin`)
	if home, err := os.UserHomeDir(); err == nil {
		add(home)
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		add(filepath.Join(cfg, "StoragePilot"))
	}
	return paths
}

// TempDirs returns safe user-owned temporary directories on Windows.
func TempDirs() []string {
	var dirs []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if seen[key] {
			return
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[key] = true
			dirs = append(dirs, clean)
		}
	}
	add(os.TempDir())
	add(os.Getenv("TEMP"))
	add(os.Getenv("TMP"))
	return dirs
}

// CacheCandidateDirs returns safely identifiable user cache directories on Windows.
func CacheCandidateDirs() []string {
	var dirs []string
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return dirs
	}
	candidates := []string{
		filepath.Join(localAppData, "Google", "Chrome", "User Data", "Default", "Cache"),
		filepath.Join(localAppData, "Microsoft", "Edge", "User Data", "Default", "Cache"),
		filepath.Join(localAppData, "Mozilla", "Firefox", "Profiles"),
		filepath.Join(localAppData, "npm-cache"),
		filepath.Join(localAppData, "pip", "Cache"),
		filepath.Join(localAppData, "Yarn", "Cache"),
		filepath.Join(localAppData, "go-build"),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			dirs = append(dirs, filepath.Clean(c))
		}
	}
	return dirs
}
