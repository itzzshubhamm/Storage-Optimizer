//go:build darwin

package platform

import (
	"os"
	"path/filepath"
)

// ProtectedPaths returns critical macOS directories that cleanup must never modify or delete.
func ProtectedPaths() []string {
	paths := []string{
		"/",
		"/System",
		"/Library",
		"/Applications",
		"/bin",
		"/sbin",
		"/usr",
		"/etc",
		"/var",
		"/private",
		"/dev",
		"/opt",
		"/cores",
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, home)
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		paths = append(paths, filepath.Join(cfg, "StoragePilot"))
	}
	return paths
}

// TempDirs returns user-owned temporary directories on macOS.
func TempDirs() []string {
	var dirs []string
	seen := make(map[string]bool)
	add := func(p string) {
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

// CacheCandidateDirs returns safely identifiable user cache directories on macOS.
func CacheCandidateDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	candidates := []string{
		filepath.Join(home, "Library", "Caches", "Google", "Chrome"),
		filepath.Join(home, "Library", "Caches", "Microsoft Edge"),
		filepath.Join(home, "Library", "Caches", "go-build"),
		filepath.Join(home, "Library", "Caches", "pip"),
		filepath.Join(home, "Library", "Caches", "Yarn"),
		filepath.Join(home, ".npm"),
	}
	var dirs []string
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			dirs = append(dirs, filepath.Clean(c))
		}
	}
	return dirs
}
