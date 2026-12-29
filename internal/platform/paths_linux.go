//go:build linux

package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// ProtectedPaths returns critical Linux directories that cleanup must never modify or delete.
func ProtectedPaths() []string {
	paths := []string{
		"/",
		"/bin",
		"/boot",
		"/dev",
		"/etc",
		"/lib",
		"/lib32",
		"/lib64",
		"/opt",
		"/proc",
		"/root",
		"/run",
		"/sbin",
		"/srv",
		"/sys",
		"/usr",
		"/var",
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, home)
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		paths = append(paths, filepath.Join(cfg, "StoragePilot"))
	}
	return paths
}

// TempDirs returns safe temporary directories on Linux.
func TempDirs() []string {
	var dirs []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[clean] = true
			dirs = append(dirs, clean)
		}
	}
	add(os.TempDir())
	return dirs
}

// CacheCandidateDirs returns safely identifiable user cache directories on Linux.
func CacheCandidateDirs() []string {
	cacheBase := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
	if cacheBase == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		cacheBase = filepath.Join(home, ".cache")
	}
	candidates := []string{
		filepath.Join(cacheBase, "google-chrome"),
		filepath.Join(cacheBase, "microsoft-edge"),
		filepath.Join(cacheBase, "mozilla"),
		filepath.Join(cacheBase, "go-build"),
		filepath.Join(cacheBase, "pip"),
		filepath.Join(cacheBase, "yarn"),
		filepath.Join(cacheBase, "thumbnails"),
	}
	var dirs []string
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			dirs = append(dirs, filepath.Clean(c))
		}
	}
	return dirs
}
