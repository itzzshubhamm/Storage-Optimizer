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
	"sync"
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
	w := newWalker(42, root, DefaultTopN, DefaultProgressInterval, nil, nil, time.Now)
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
	if res.ScanID != 42 {
		t.Errorf("ScanID = %d, want 42", res.ScanID)
	}
}

func TestWalkerIrregularEntriesSkipped(t *testing.T) {
	root := filepath.Clean(`C:\virtual_root`)
	w := newWalker(5, root, DefaultTopN, DefaultProgressInterval, nil, nil, time.Now)
	ctx := context.Background()

	rootEntry := stubDirEntry{name: "virtual_root", mode: fs.ModeDir, info: stubFileInfo{name: "virtual_root", mode: fs.ModeDir}}
	if err := w.visit(ctx, root, rootEntry, nil); err != nil {
		t.Fatalf("visit root: %v", err)
	}

	// Irregular non-directory entry (e.g., Windows AppExecLink or reparse alias).
	irregFile := stubDirEntry{name: "alias.exe", mode: fs.ModeIrregular, info: stubFileInfo{name: "alias.exe", size: 999, mode: fs.ModeIrregular}}
	if err := w.visit(ctx, filepath.Join(root, "alias.exe"), irregFile, nil); err != nil {
		t.Fatalf("visit irregular file returned %v, want nil", err)
	}

	// Irregular directory entry must return fs.SkipDir.
	irregDir := stubDirEntry{name: "irreg_dir", mode: fs.ModeDir | fs.ModeIrregular}
	if err := w.visit(ctx, filepath.Join(root, "irreg_dir"), irregDir, nil); !errors.Is(err, fs.SkipDir) {
		t.Fatalf("visit irregular dir returned %v, want fs.SkipDir", err)
	}

	// Regular file must still be counted.
	realFile := stubDirEntry{name: "real.txt", mode: 0, info: stubFileInfo{name: "real.txt", size: 123}}
	if err := w.visit(ctx, filepath.Join(root, "real.txt"), realFile, nil); err != nil {
		t.Fatalf("visit real file: %v", err)
	}

	for len(w.stack) > 0 {
		w.popFrame()
	}
	var res ScanResult
	w.finalize(&res)

	if res.TotalFiles != 1 || res.TotalBytes != 123 || res.TotalDirs != 0 || res.FailedPaths != 0 {
		t.Errorf("unexpected result after skipping irregular entries: %+v", res)
	}
}

func TestWalkerInaccessibleRootReturnsError(t *testing.T) {
	root := filepath.Clean(`C:\locked_root`)
	w := newWalker(9, root, DefaultTopN, DefaultProgressInterval, nil, nil, time.Now)
	ctx := context.Background()

	rootEntry := stubDirEntry{name: "locked_root", mode: fs.ModeDir, info: stubFileInfo{name: "locked_root", mode: fs.ModeDir}}
	if err := w.visit(ctx, root, rootEntry, nil); err != nil {
		t.Fatalf("visit root (1st call) returned %v", err)
	}
	err := w.visit(ctx, root, rootEntry, fs.ErrPermission)
	if !errors.Is(err, ErrInaccessiblePath) {
		t.Fatalf("err = %v, want errors.Is(_, ErrInaccessiblePath)", err)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want errors.Is(_, fs.ErrPermission)", err)
	}
	if w.failedPaths != 1 {
		t.Errorf("failedPaths = %d, want 1", w.failedPaths)
	}
}

func TestScanProgressThrottlingMonotonicAndFinal(t *testing.T) {
	root := filepath.Clean(`C:\virtual_root`)

	var clockMu sync.Mutex
	curTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fakeNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curTime = curTime.Add(d)
		clockMu.Unlock()
	}

	var events []Progress
	w := newWalker(7, root, DefaultTopN, 150*time.Millisecond, func(p Progress) {
		events = append(events, p)
	}, nil, fakeNow)
	ctx := context.Background()

	// Initial emit (simulating start of walk).
	w.emitForced(root)

	rootEntry := stubDirEntry{name: "virtual_root", mode: fs.ModeDir, info: stubFileInfo{name: "virtual_root", mode: fs.ModeDir}}
	if err := w.visit(ctx, root, rootEntry, nil); err != nil {
		t.Fatalf("visit root: %v", err)
	}

	// Visit 5 files without advancing past 150ms: no mid-scan emits should happen.
	for i := 0; i < 5; i++ {
		advance(10 * time.Millisecond)
		name := fmt.Sprintf("f%d.bin", i)
		entry := stubDirEntry{name: name, mode: 0, info: stubFileInfo{name: name, size: 100}}
		if err := w.visit(ctx, filepath.Join(root, name), entry, nil); err != nil {
			t.Fatalf("visit %s: %v", name, err)
		}
	}
	if len(events) != 1 {
		t.Fatalf("got %d events before interval elapsed, want 1 (initial only)", len(events))
	}

	// Advance past 150ms; next file should trigger exactly one throttled emit.
	advance(150 * time.Millisecond)
	entry := stubDirEntry{name: "f5.bin", mode: 0, info: stubFileInfo{name: "f5.bin", size: 200}}
	if err := w.visit(ctx, filepath.Join(root, "f5.bin"), entry, nil); err != nil {
		t.Fatalf("visit f5.bin: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events after interval elapsed, want 2", len(events))
	}

	// Remaining files within the next window should be throttled again.
	advance(20 * time.Millisecond)
	entry2 := stubDirEntry{name: "f6.bin", mode: 0, info: stubFileInfo{name: "f6.bin", size: 50}}
	if err := w.visit(ctx, filepath.Join(root, "f6.bin"), entry2, nil); err != nil {
		t.Fatalf("visit f6.bin: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events inside throttle window, want 2", len(events))
	}

	// Final emit on cancel/error (pathOverride == "") must preserve the last visited path.
	w.emitForced("")
	if len(events) != 3 {
		t.Fatalf("got %d total events, want 3", len(events))
	}
	if events[2].CurrentPath != filepath.Join(root, "f6.bin") {
		t.Errorf("cancel final CurrentPath = %q, want %q", events[2].CurrentPath, filepath.Join(root, "f6.bin"))
	}

	// Final emit on completion passes root explicitly with exact final totals.
	w.emitForced(root)
	if len(events) != 4 {
		t.Fatalf("got %d total events, want 4", len(events))
	}

	for i, ev := range events {
		if ev.ScanID != 7 {
			t.Errorf("event[%d].ScanID = %d, want 7", i, ev.ScanID)
		}
		if i > 0 {
			prev := events[i-1]
			if ev.TotalFiles < prev.TotalFiles || ev.TotalDirs < prev.TotalDirs ||
				ev.TotalBytes < prev.TotalBytes || ev.FailedPaths < prev.FailedPaths {
				t.Errorf("non-monotonic progress from %+v to %+v", prev, ev)
			}
		}
	}

	final := events[len(events)-1]
	if final.TotalFiles != 7 || final.TotalBytes != 750 || final.CurrentPath != root {
		t.Errorf("unexpected final progress event: %+v", final)
	}
}

func TestScanProgressHeartbeatDuringSlowScan(t *testing.T) {
	root := filepath.Clean(`C:\slow_root`)
	heartbeatCh := make(chan Progress, 4)

	w := newWalker(11, root, DefaultTopN, 20*time.Millisecond, func(p Progress) {
		select {
		case heartbeatCh <- p:
		default:
		}
	}, nil, time.Now)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Seed an initial snapshot and emit.
	w.updateSnapshot(filepath.Join(root, "stalled_dir"))
	w.emitForced(filepath.Join(root, "stalled_dir"))
	// Drain initial event.
	<-heartbeatCh

	stop := w.startHeartbeat(ctx)
	select {
	case ev := <-heartbeatCh:
		if ev.ScanID != 11 {
			t.Errorf("heartbeat ScanID = %d, want 11", ev.ScanID)
		}
		if ev.CurrentPath != filepath.Join(root, "stalled_dir") {
			t.Errorf("heartbeat CurrentPath = %q, want stalled_dir", ev.CurrentPath)
		}
	case <-time.After(3 * time.Second):
		stop()
		t.Fatal("timed out waiting for heartbeat progress event")
	}

	// Stopping the heartbeat must wait for goroutine exit cleanly.
	stop()
	stop() // idempotent
}

func TestScanFinalProgressPreservesPathOnCancel(t *testing.T) {
	root := t.TempDir()
	subDir := filepath.Join(root, "sub")
	createTestFile(t, filepath.Join(subDir, "a.bin"), 100)
	createTestFile(t, filepath.Join(subDir, "b.bin"), 100)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var events []Progress
	var canceledOnce sync.Once
	s := New(ScanOptions{
		ScanID:           21,
		ProgressInterval: time.Hour, // only initial + final should emit
		OnProgress: func(p Progress) {
			mu.Lock()
			events = append(events, p)
			mu.Unlock()
			canceledOnce.Do(cancel)
		},
	})

	res, err := s.Scan(ctx, root)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if !res.Canceled {
		t.Fatal("expected res.Canceled = true")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) < 2 {
		t.Fatalf("expected initial and final progress events, got %d: %+v", len(events), events)
	}
	for i, ev := range events {
		if ev.ScanID != 21 {
			t.Errorf("event[%d].ScanID = %d, want 21", i, ev.ScanID)
		}
	}
	final := events[len(events)-1]
	if final.TotalFiles != res.TotalFiles || final.TotalBytes != res.TotalBytes {
		t.Errorf("final progress %+v does not match result %+v", final, res)
	}
}

func TestScanAbsolutePathNormalization(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "rel_target")
	createTestFile(t, filepath.Join(sub, "item.txt"), 42)

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(base); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	res, err := New(ScanOptions{ScanID: 3}).Scan(context.Background(), "rel_target")
	if err != nil {
		t.Fatalf("Scan(relative) error: %v", err)
	}
	if !filepath.IsAbs(res.RootPath) {
		t.Fatalf("RootPath = %q is not absolute", res.RootPath)
	}
	wantRoot := filepath.Clean(sub)
	if res.RootPath != wantRoot {
		t.Errorf("RootPath = %q, want %q", res.RootPath, wantRoot)
	}
	if len(res.LargestFiles) != 1 || !filepath.IsAbs(res.LargestFiles[0].Path) {
		t.Errorf("expected absolute file path, got %+v", res.LargestFiles)
	}
}
