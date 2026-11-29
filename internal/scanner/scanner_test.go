package scanner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func createTestFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", path, err)
	}
	data := make([]byte, size)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", path, err)
	}
}

func TestScanEmptyDirectory(t *testing.T) {
	root := t.TempDir()

	res, err := New(ScanOptions{}).Scan(context.Background(), root)
	if err != nil {
		t.Fatalf("Scan() returned error: %v", err)
	}
	if res.RootPath != filepath.Clean(root) {
		t.Errorf("RootPath = %q, want %q", res.RootPath, filepath.Clean(root))
	}
	if res.TotalFiles != 0 {
		t.Errorf("TotalFiles = %d, want 0", res.TotalFiles)
	}
	if res.TotalDirs != 0 {
		t.Errorf("TotalDirs = %d, want 0", res.TotalDirs)
	}
	if res.TotalBytes != 0 {
		t.Errorf("TotalBytes = %d, want 0", res.TotalBytes)
	}
	if res.FailedPaths != 0 {
		t.Errorf("FailedPaths = %d, want 0", res.FailedPaths)
	}
	if res.Canceled {
		t.Error("Canceled = true, want false")
	}
	if len(res.LargestFiles) != 0 {
		t.Errorf("len(LargestFiles) = %d, want 0", len(res.LargestFiles))
	}
	if len(res.LargestDirs) != 0 {
		t.Errorf("len(LargestDirs) = %d, want 0", len(res.LargestDirs))
	}
	if res.StartedAt.IsZero() || res.CompletedAt.IsZero() {
		t.Error("expected non-zero StartedAt and CompletedAt timestamps")
	}
}

func TestScanFilesAndMetadata(t *testing.T) {
	root := t.TempDir()
	f1 := filepath.Join(root, "alpha.TXT")
	f2 := filepath.Join(root, "beta.log")
	createTestFile(t, f1, 150)
	createTestFile(t, f2, 420)

	res, err := New(ScanOptions{}).Scan(context.Background(), root)
	if err != nil {
		t.Fatalf("Scan() returned error: %v", err)
	}
	if res.TotalFiles != 2 {
		t.Errorf("TotalFiles = %d, want 2", res.TotalFiles)
	}
	if res.TotalDirs != 0 {
		t.Errorf("TotalDirs = %d, want 0", res.TotalDirs)
	}
	if res.TotalBytes != 570 {
		t.Errorf("TotalBytes = %d, want 570", res.TotalBytes)
	}
	if len(res.LargestFiles) != 2 {
		t.Fatalf("len(LargestFiles) = %d, want 2", len(res.LargestFiles))
	}

	top := res.LargestFiles[0]
	if top.Path != f2 || top.Name != "beta.log" || top.Extension != ".log" || top.Size != 420 || top.IsDir {
		t.Errorf("unexpected top file: %+v", top)
	}
	second := res.LargestFiles[1]
	if second.Path != f1 || second.Extension != ".txt" || second.Size != 150 {
		t.Errorf("unexpected second file: %+v", second)
	}
}

func TestScanNestedDirectoriesAndTopN(t *testing.T) {
	root := t.TempDir()

	// Root file
	createTestFile(t, filepath.Join(root, "root.bin"), 50)

	// small/ -> 100 bytes
	createTestFile(t, filepath.Join(root, "small", "s.txt"), 100)

	// medium/ -> 300 bytes directly, plus empty nested dir
	createTestFile(t, filepath.Join(root, "medium", "m1.dat"), 300)
	if err := os.MkdirAll(filepath.Join(root, "medium", "empty_child"), 0o755); err != nil {
		t.Fatal(err)
	}

	// large/ -> 200 directly + 500 in nested/ + 100 in z_after_nested.bin = 800 total
	createTestFile(t, filepath.Join(root, "large", "a.bin"), 200)
	createTestFile(t, filepath.Join(root, "large", "nested", "deep.bin"), 500)
	createTestFile(t, filepath.Join(root, "large", "z_after.bin"), 100)

	res, err := New(ScanOptions{TopN: 3}).Scan(context.Background(), root)
	if err != nil {
		t.Fatalf("Scan() returned error: %v", err)
	}

	// Files: root.bin, s.txt, m1.dat, a.bin, deep.bin, z_after.bin => 6 files
	if res.TotalFiles != 6 {
		t.Errorf("TotalFiles = %d, want 6", res.TotalFiles)
	}
	// Dirs: small, medium, empty_child, large, nested => 5 dirs
	if res.TotalDirs != 5 {
		t.Errorf("TotalDirs = %d, want 5", res.TotalDirs)
	}
	// Bytes: 50 + 100 + 300 + 200 + 500 + 100 = 1250
	if res.TotalBytes != 1250 {
		t.Errorf("TotalBytes = %d, want 1250", res.TotalBytes)
	}

	// Top 3 files: deep.bin (500), m1.dat (300), a.bin (200)
	if len(res.LargestFiles) != 3 {
		t.Fatalf("len(LargestFiles) = %d, want 3", len(res.LargestFiles))
	}
	wantFileSizes := []int64{500, 300, 200}
	for i, wantSize := range wantFileSizes {
		if res.LargestFiles[i].Size != wantSize {
			t.Errorf("LargestFiles[%d].Size = %d, want %d", i, res.LargestFiles[i].Size, wantSize)
		}
	}

	// Top 3 dirs: large (800), large/nested (500), medium (300)
	if len(res.LargestDirs) != 3 {
		t.Fatalf("len(LargestDirs) = %d, want 3", len(res.LargestDirs))
	}
	wantDirs := []struct {
		path string
		size int64
	}{
		{filepath.Join(root, "large"), 800},
		{filepath.Join(root, "large", "nested"), 500},
		{filepath.Join(root, "medium"), 300},
	}
	for i, want := range wantDirs {
		got := res.LargestDirs[i]
		if got.Path != want.path || got.Size != want.size || !got.IsDir {
			t.Errorf("LargestDirs[%d] = (%q, %d, isDir=%v), want (%q, %d, true)",
				i, got.Path, got.Size, got.IsDir, want.path, want.size)
		}
	}
}

func TestScanInvalidPaths(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "single.txt")
	createTestFile(t, filePath, 10)

	cases := []struct {
		name string
		path string
	}{
		{name: "empty", path: "   "},
		{name: "nonexistent", path: filepath.Join(t.TempDir(), "does-not-exist")},
		{name: "file_not_dir", path: filePath},
	}

	s := New(ScanOptions{})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Scan(context.Background(), tc.path)
			if !errors.Is(err, ErrInvalidPath) {
				t.Errorf("Scan(%q) error = %v, want errors.Is(_, ErrInvalidPath)", tc.path, err)
			}
		})
	}
}

func TestScanCancellation(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 250; i++ {
		createTestFile(t, filepath.Join(root, fmt.Sprintf("dir_%02d", i/25), fmt.Sprintf("f_%03d.txt", i)), 10)
	}

	t.Run("already_canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		res, err := New(ScanOptions{}).Scan(ctx, root)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if !res.Canceled {
			t.Error("res.Canceled = false, want true")
		}
	})

	t.Run("canceled_mid_scan", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var progressCalls int
		s := New(ScanOptions{
			OnProgress: func(p Progress) {
				progressCalls++
				cancel()
			},
		})

		res, err := s.Scan(ctx, root)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if !res.Canceled {
			t.Error("res.Canceled = false, want true")
		}
		if progressCalls == 0 {
			t.Error("expected OnProgress to be called before cancellation")
		}
		if res.TotalFiles >= 250 {
			t.Errorf("TotalFiles = %d, expected early termination below 250", res.TotalFiles)
		}
	})
}

func TestScanInaccessiblePath(t *testing.T) {
	root := t.TempDir()
	goodFile := filepath.Join(root, "accessible.txt")
	createTestFile(t, goodFile, 256)

	lockedDir := filepath.Join(root, "locked")
	createTestFile(t, filepath.Join(lockedDir, "secret.txt"), 512)

	if runtime.GOOS == "windows" {
		// Deny read/list permission to the current user using Windows ACLs.
		username := os.Getenv("USERNAME")
		if username == "" {
			t.Skip("USERNAME environment variable is empty")
		}
		denyCmd := exec.Command("icacls", lockedDir, "/deny", username+":(OI)(CI)(R)")
		if out, err := denyCmd.CombinedOutput(); err != nil {
			t.Skipf("icacls deny failed (%v): %s", err, strings.TrimSpace(string(out)))
		}
		t.Cleanup(func() {
			_ = exec.Command("icacls", lockedDir, "/remove:d", username).Run()
		})
	} else {
		if err := os.Chmod(lockedDir, 0o000); err != nil {
			t.Fatalf("Chmod: %v", err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(lockedDir, 0o755)
		})
	}

	// Confirm the OS actually denies reading lockedDir before running the scanner assertion.
	if _, err := os.ReadDir(lockedDir); err == nil {
		t.Skip("current process retains permission to read lockedDir (e.g. elevated privileges)")
	}

	res, err := New(ScanOptions{}).Scan(context.Background(), root)
	if err != nil {
		t.Fatalf("Scan() should continue past inaccessible dirs, got error: %v", err)
	}
	if res.TotalFiles != 1 || res.TotalBytes != 256 {
		t.Errorf("got TotalFiles=%d TotalBytes=%d, want 1 and 256", res.TotalFiles, res.TotalBytes)
	}
	if res.FailedPaths < 1 {
		t.Errorf("FailedPaths = %d, want >= 1", res.FailedPaths)
	}
	if len(res.Errors) == 0 {
		t.Error("expected recorded error for inaccessible directory")
	}
}

func TestScanSkipsSymlinksAndJunctions(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()

	createTestFile(t, filepath.Join(root, "real.bin"), 128)
	createTestFile(t, filepath.Join(external, "outside.bin"), 4096)

	createdLink := false

	if runtime.GOOS == "windows" {
		junctionPath := filepath.Join(root, "ext_junction")
		cmd := exec.Command("cmd", "/c", "mklink", "/J", junctionPath, external)
		if out, err := cmd.CombinedOutput(); err == nil {
			createdLink = true
			cyclePath := filepath.Join(root, "cycle_junction")
			if outCycle, errCycle := exec.Command("cmd", "/c", "mklink", "/J", cyclePath, root).CombinedOutput(); errCycle != nil {
				t.Logf("cycle junction skipped (%v): %s", errCycle, strings.TrimSpace(string(outCycle)))
			}
		} else {
			t.Logf("mklink /J unavailable (%v): %s", err, strings.TrimSpace(string(out)))
		}
	}

	symlinkTarget := filepath.Join(external, "outside.bin")
	symlinkFile := filepath.Join(root, "link.bin")
	if err := os.Symlink(symlinkTarget, symlinkFile); err == nil {
		createdLink = true
		dirLink := filepath.Join(root, "dir_link")
		if err := os.Symlink(external, dirLink); err != nil {
			t.Fatalf("os.Symlink dir failed: %v", err)
		}
	} else {
		t.Logf("os.Symlink unavailable: %v", err)
	}

	if !createdLink {
		t.Skip("OS/environment does not permit creating symlinks or directory junctions")
	}

	res, err := New(ScanOptions{}).Scan(context.Background(), root)
	if err != nil {
		t.Fatalf("Scan() returned error: %v", err)
	}
	if res.TotalFiles != 1 {
		t.Errorf("TotalFiles = %d, want 1 (symlinks/junctions must not be counted)", res.TotalFiles)
	}
	if res.TotalBytes != 128 {
		t.Errorf("TotalBytes = %d, want 128", res.TotalBytes)
	}
	if res.TotalDirs != 0 {
		t.Errorf("TotalDirs = %d, want 0 (junctions/symlinks must not be traversed)", res.TotalDirs)
	}
}

type stubFileInfo struct {
	name    string
	size    int64
	mode    fs.FileMode
	modTime time.Time
}

func (s stubFileInfo) Name() string       { return s.name }
func (s stubFileInfo) Size() int64        { return s.size }
func (s stubFileInfo) Mode() fs.FileMode  { return s.mode }
func (s stubFileInfo) ModTime() time.Time { return s.modTime }
func (s stubFileInfo) IsDir() bool        { return s.mode.IsDir() }
func (s stubFileInfo) Sys() any           { return nil }

type stubDirEntry struct {
	name    string
	mode    fs.FileMode
	info    fs.FileInfo
	infoErr error
}

func (d stubDirEntry) Name() string { return d.name }
func (d stubDirEntry) IsDir() bool  { return d.mode.IsDir() }
func (d stubDirEntry) Type() fs.FileMode {
	return d.mode.Type()
}
func (d stubDirEntry) Info() (fs.FileInfo, error) {
	if d.infoErr != nil {
		return nil, d.infoErr
	}
	return d.info, nil
}

func TestWalkerErrorAndSymlinkHandling(t *testing.T) {
	root := filepath.Clean(`C:\virtual_root`)
	w := newWalker(root, DefaultTopN, nil)
	ctx := context.Background()

	// Root directory entry.
	rootEntry := stubDirEntry{name: "virtual_root", mode: fs.ModeDir, info: stubFileInfo{name: "virtual_root", mode: fs.ModeDir}}
	if err := w.visit(ctx, root, rootEntry, nil); err != nil {
		t.Fatalf("visit root: %v", err)
	}

	// Regular file inside root.
	fileEntry := stubDirEntry{name: "ok.txt", mode: 0, info: stubFileInfo{name: "ok.txt", size: 300}}
	if err := w.visit(ctx, filepath.Join(root, "ok.txt"), fileEntry, nil); err != nil {
		t.Fatalf("visit ok.txt: %v", err)
	}

	// File that disappeared before Info() was read.
	vanishedEntry := stubDirEntry{name: "gone.tmp", mode: 0, infoErr: fs.ErrNotExist}
	if err := w.visit(ctx, filepath.Join(root, "gone.tmp"), vanishedEntry, nil); err != nil {
		t.Fatalf("visit vanished file returned %v, want nil", err)
	}

	// Symlink file and Windows junction / symlink dir must be skipped without descending.
	symlinkFile := stubDirEntry{name: "link.bin", mode: fs.ModeSymlink}
	if err := w.visit(ctx, filepath.Join(root, "link.bin"), symlinkFile, nil); err != nil {
		t.Fatalf("visit symlink file returned %v, want nil", err)
	}
	junctionEntry := stubDirEntry{name: "junction", mode: fs.ModeSymlink}
	if err := w.visit(ctx, filepath.Join(root, "junction"), junctionEntry, nil); err != nil {
		t.Fatalf("visit junction returned %v, want nil", err)
	}
	reparseDir := stubDirEntry{name: "reparse_dir", mode: fs.ModeDir | fs.ModeIrregular}
	if err := w.visit(ctx, filepath.Join(root, "reparse_dir"), reparseDir, nil); !errors.Is(err, fs.SkipDir) {
		t.Fatalf("visit reparse_dir returned %v, want fs.SkipDir", err)
	}

	// Directory whose os.ReadDir fails with ErrPermission on the second WalkDir callback.
	lockedPath := filepath.Join(root, "locked")
	lockedEntry := stubDirEntry{name: "locked", mode: fs.ModeDir, info: stubFileInfo{name: "locked", mode: fs.ModeDir}}
	if err := w.visit(ctx, lockedPath, lockedEntry, nil); err != nil {
		t.Fatalf("visit locked (1st call) returned %v", err)
	}
	if err := w.visit(ctx, lockedPath, lockedEntry, fs.ErrPermission); !errors.Is(err, fs.SkipDir) {
		t.Fatalf("visit locked (2nd call) returned %v, want fs.SkipDir", err)
	}

	// Sibling file after locked dir must still be scanned.
	afterEntry := stubDirEntry{name: "after.txt", mode: 0, info: stubFileInfo{name: "after.txt", size: 200}}
	if err := w.visit(ctx, filepath.Join(root, "after.txt"), afterEntry, nil); err != nil {
		t.Fatalf("visit after.txt: %v", err)
	}

	for len(w.stack) > 0 {
		w.popFrame()
	}

	var res ScanResult
	w.finalize(&res)

	if res.TotalFiles != 2 {
		t.Errorf("TotalFiles = %d, want 2", res.TotalFiles)
	}
	if res.TotalBytes != 500 {
		t.Errorf("TotalBytes = %d, want 500", res.TotalBytes)
	}
	if res.FailedPaths != 2 {
		t.Errorf("FailedPaths = %d, want 2", res.FailedPaths)
	}
	if len(res.Errors) != 2 {
		t.Errorf("len(Errors) = %d, want 2", len(res.Errors))
	}
}
