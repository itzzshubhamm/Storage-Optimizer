package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"storage-pilot/internal/auth"
	"storage-pilot/internal/duplicates"
	"storage-pilot/internal/scanner"
	"storage-pilot/internal/store"
)

type fakeAuthProvider struct {
	mu      sync.Mutex
	user    auth.User
	signOut bool
}

func (f *fakeAuthProvider) SignUp(_ context.Context, email, _ string) (auth.User, *auth.Session, error) {
	u := auth.User{ID: "u-test", Email: email, EmailConfirmedAt: "2026-01-01T00:00:00Z", EmailVerified: true}
	return u, &auth.Session{
		AccessToken:     "tok-test",
		RefreshToken:    "ref-test",
		ExpiresAt:       time.Now().Add(time.Hour),
		LastValidatedAt: time.Now(),
		User:            u,
	}, nil
}

func (f *fakeAuthProvider) SignIn(_ context.Context, email, _ string) (*auth.Session, error) {
	u := auth.User{ID: "u-test", Email: email, EmailConfirmedAt: "2026-01-01T00:00:00Z", EmailVerified: true}
	return &auth.Session{
		AccessToken:     "tok-test",
		RefreshToken:    "ref-test",
		ExpiresAt:       time.Now().Add(time.Hour),
		LastValidatedAt: time.Now(),
		User:            u,
	}, nil
}

func (f *fakeAuthProvider) Refresh(_ context.Context, _ string) (*auth.Session, error) {
	u := auth.User{ID: "u-test", Email: "tester@example.com", EmailVerified: true}
	return &auth.Session{
		AccessToken:     "tok-refreshed",
		RefreshToken:    "ref-refreshed",
		ExpiresAt:       time.Now().Add(time.Hour),
		LastValidatedAt: time.Now(),
		User:            u,
	}, nil
}

func (f *fakeAuthProvider) GetUser(_ context.Context, _ string) (auth.User, error) {
	return auth.User{ID: "u-test", Email: "tester@example.com", EmailVerified: true}, nil
}

func (f *fakeAuthProvider) SignOut(_ context.Context, _ string) error {
	f.mu.Lock()
	f.signOut = true
	f.mu.Unlock()
	return nil
}

func (f *fakeAuthProvider) RequestPasswordReset(_ context.Context, _ string) error {
	return nil
}

type memAuthStore struct {
	mu   sync.Mutex
	sess *auth.Session
}

func (m *memAuthStore) Load() (*auth.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sess, nil
}
func (m *memAuthStore) Save(s *auth.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sess = s
	return nil
}
func (m *memAuthStore) Clear() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sess = nil
	return nil
}

func attachTestAuth(t *testing.T, svc *App, signedIn bool) *fakeAuthProvider {
	t.Helper()
	prov := &fakeAuthProvider{}
	mgr := auth.NewManager(prov, &memAuthStore{}, auth.DefaultOfflineGrace, nil)
	svc.mu.Lock()
	svc.authMgr = mgr
	svc.mu.Unlock()
	if signedIn {
		if _, err := svc.SignIn("tester@example.com", "secret123"); err != nil {
			t.Fatalf("attachTestAuth SignIn: %v", err)
		}
	}
	return prov
}

type stubRunner struct {
	scanFn func(ctx context.Context, root string) (scanner.ScanResult, error)
}

func (s stubRunner) Scan(ctx context.Context, root string) (scanner.ScanResult, error) {
	return s.scanFn(ctx, root)
}

func TestAppListDrives(t *testing.T) {
	svc := New(nil)
	attachTestAuth(t, svc, true)
	drivesList, err := svc.ListDrives()
	if err != nil {
		t.Fatalf("ListDrives() returned error: %v", err)
	}
	if len(drivesList) == 0 {
		t.Fatal("ListDrives() returned 0 drives")
	}
}

func TestAppScanPath(t *testing.T) {
	dir := t.TempDir()
	svc := New(nil)
	attachTestAuth(t, svc, true)

	res, err := svc.ScanPath(dir)
	if err != nil {
		t.Fatalf("ScanPath(%q) returned error: %v", dir, err)
	}
	if res.ScanID != 1 {
		t.Errorf("ScanID = %d, want 1", res.ScanID)
	}
	if res.RootPath != filepath.Clean(dir) {
		t.Errorf("RootPath = %q, want %q", res.RootPath, filepath.Clean(dir))
	}
}

func TestAppScanIDsMonotonicAndPropagated(t *testing.T) {
	dir := t.TempDir()

	var mu sync.Mutex
	var progressIDs []uint64
	svc := New(func(p scanner.Progress) {
		mu.Lock()
		progressIDs = append(progressIDs, p.ScanID)
		mu.Unlock()
	})
	attachTestAuth(t, svc, true)

	for wantID := uint64(1); wantID <= 3; wantID++ {
		res, err := svc.ScanPath(dir)
		if err != nil {
			t.Fatalf("scan %d error: %v", wantID, err)
		}
		if res.ScanID != wantID {
			t.Fatalf("scan %d got ScanID=%d", wantID, res.ScanID)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(progressIDs) < 3 {
		t.Fatalf("expected progress events for all scans, got %v", progressIDs)
	}
	seen := make(map[uint64]bool)
	for _, id := range progressIDs {
		seen[id] = true
	}
	for wantID := uint64(1); wantID <= 3; wantID++ {
		if !seen[wantID] {
			t.Errorf("missing progress event with ScanID=%d; got %v", wantID, progressIDs)
		}
	}
}

func TestAppOverlappingScansReplaceWithoutClobberingCancel(t *testing.T) {
	dir := t.TempDir()

	scan1Started := make(chan struct{})
	scan1Canceled := make(chan struct{})
	allowScan1Exit := make(chan struct{})
	scan2Started := make(chan struct{})
	scan2Canceled := make(chan struct{})

	var activeCount atomic.Int32
	var maxActive atomic.Int32
	var callNum atomic.Int32

	svc := New(nil)
	attachTestAuth(t, svc, true)
	svc.scannerFactory = func(opts scanner.ScanOptions) scannerRunner {
		n := callNum.Add(1)
		return stubRunner{scanFn: func(ctx context.Context, root string) (scanner.ScanResult, error) {
			cur := activeCount.Add(1)
			defer activeCount.Add(-1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}

			if n == 1 {
				close(scan1Started)
				<-ctx.Done()
				close(scan1Canceled)
				<-allowScan1Exit
				return scanner.ScanResult{ScanID: opts.ScanID, RootPath: root, Canceled: true}, ctx.Err()
			}
			close(scan2Started)
			<-ctx.Done()
			close(scan2Canceled)
			return scanner.ScanResult{ScanID: opts.ScanID, RootPath: root, Canceled: true}, ctx.Err()
		}}
	}

	type outcome struct {
		res scanner.ScanResult
		err error
	}
	res1Ch := make(chan outcome, 1)
	res2Ch := make(chan outcome, 1)

	go func() {
		res, err := svc.ScanPath(dir)
		res1Ch <- outcome{res: res, err: err}
	}()
	<-scan1Started

	// Launch scan 2 while scan 1 is still active and blocked from exiting.
	go func() {
		res, err := svc.ScanPath(dir)
		res2Ch <- outcome{res: res, err: err}
	}()

	select {
	case <-scan1Canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for scan 1 to be canceled by scan 2")
	}

	// Scan 2 must not start running while scan 1 has not exited.
	select {
	case <-scan2Started:
		t.Fatal("scan 2 started while scan 1 was still running")
	default:
	}

	// Allow scan 1 to exit; its defer must NOT clear scan 2's cancellation handle.
	close(allowScan1Exit)
	out1 := <-res1Ch
	if out1.err != nil {
		t.Fatalf("scan 1 unexpected error: %v", out1.err)
	}
	if !out1.res.Canceled || out1.res.ScanID != 1 {
		t.Errorf("scan 1 result = {ScanID:%d, Canceled:%v}, want {1, true}", out1.res.ScanID, out1.res.Canceled)
	}

	select {
	case <-scan2Started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for scan 2 to start")
	}

	// CancelScan must still target scan 2.
	svc.CancelScan()
	select {
	case <-scan2Canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("CancelScan did not cancel scan 2 (older scan defer may have cleared active handle)")
	}

	out2 := <-res2Ch
	if out2.err != nil {
		t.Fatalf("scan 2 unexpected error: %v", out2.err)
	}
	if !out2.res.Canceled || out2.res.ScanID != 2 {
		t.Errorf("scan 2 result = {ScanID:%d, Canceled:%v}, want {2, true}", out2.res.ScanID, out2.res.Canceled)
	}
	if maxActive.Load() != 1 {
		t.Errorf("max simultaneous scans = %d, want 1", maxActive.Load())
	}
}

func TestAppInvalidPathDoesNotCancelActiveScan(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	scanStarted := make(chan struct{})
	releaseScan := make(chan struct{})

	svc := New(nil)
	attachTestAuth(t, svc, true)
	svc.scannerFactory = func(opts scanner.ScanOptions) scannerRunner {
		return stubRunner{scanFn: func(ctx context.Context, root string) (scanner.ScanResult, error) {
			close(scanStarted)
			<-releaseScan
			if ctx.Err() != nil {
				return scanner.ScanResult{ScanID: opts.ScanID, RootPath: root, Canceled: true}, ctx.Err()
			}
			return scanner.ScanResult{ScanID: opts.ScanID, RootPath: root, TotalFiles: 3}, nil
		}}
	}

	done := make(chan struct {
		res scanner.ScanResult
		err error
	}, 1)
	go func() {
		res, err := svc.ScanPath(dir)
		done <- struct {
			res scanner.ScanResult
			err error
		}{res: res, err: err}
	}()
	<-scanStarted

	if _, err := svc.ScanPath(missing); !errors.Is(err, scanner.ErrInvalidPath) {
		t.Fatalf("ScanPath(invalid) err = %v, want ErrInvalidPath", err)
	}

	close(releaseScan)
	out := <-done
	if out.err != nil {
		t.Fatalf("active scan returned error: %v", out.err)
	}
	if out.res.Canceled {
		t.Fatal("invalid scan request canceled the active valid scan")
	}
	if out.res.TotalFiles != 3 || out.res.ScanID != 1 {
		t.Errorf("unexpected active scan result: %+v", out.res)
	}
}

func TestAppShutdownCancelsAndWaitsForActiveScan(t *testing.T) {
	dir := t.TempDir()

	scanStarted := make(chan struct{})
	scanCanceled := make(chan struct{})
	allowExit := make(chan struct{})

	st := openAppTestStore(t)
	svc := NewWithStore(nil, st)
	attachTestAuth(t, svc, true)
	if err := svc.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup: %v", err)
	}
	svc.scannerFactory = func(opts scanner.ScanOptions) scannerRunner {
		return stubRunner{scanFn: func(ctx context.Context, root string) (scanner.ScanResult, error) {
			close(scanStarted)
			<-ctx.Done()
			close(scanCanceled)
			<-allowExit
			return scanner.ScanResult{ScanID: opts.ScanID, RootPath: root, Canceled: true}, ctx.Err()
		}}
	}

	scanDone := make(chan error, 1)
	go func() {
		_, err := svc.ScanPath(dir)
		scanDone <- err
	}()
	<-scanStarted

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- svc.ServiceShutdown()
	}()

	select {
	case <-scanCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for shutdown to cancel active scan")
	}

	// Shutdown must wait until the active scan actually exits.
	select {
	case err := <-shutdownDone:
		t.Fatalf("ServiceShutdown returned early (err=%v) before active scan exited", err)
	default:
	}

	close(allowExit)
	if err := <-shutdownDone; err != nil {
		t.Fatalf("ServiceShutdown returned error: %v", err)
	}
	if err := <-scanDone; err != nil {
		t.Fatalf("canceled scan returned error: %v", err)
	}

	if _, err := svc.ScanPath(dir); !errors.Is(err, ErrAppShuttingDown) {
		t.Fatalf("ScanPath after shutdown err = %v, want ErrAppShuttingDown", err)
	}
}

func TestAppThreeWayScanReplacementChain(t *testing.T) {
	dir := t.TempDir()

	scan1Started := make(chan struct{})
	scan1Canceled := make(chan struct{})
	allowScan1Exit := make(chan struct{})
	scan3Started := make(chan struct{})
	var scan2Ran atomic.Bool
	var callNum atomic.Int32

	svc := New(nil)
	attachTestAuth(t, svc, true)
	svc.scannerFactory = func(opts scanner.ScanOptions) scannerRunner {
		id := opts.ScanID
		callNum.Add(1)
		return stubRunner{scanFn: func(ctx context.Context, root string) (scanner.ScanResult, error) {
			if id == 1 {
				close(scan1Started)
				<-ctx.Done()
				close(scan1Canceled)
				<-allowScan1Exit
				return scanner.ScanResult{ScanID: id, RootPath: root, Canceled: true}, ctx.Err()
			}
			if id == 2 {
				scan2Ran.Store(true)
				return scanner.ScanResult{ScanID: id, RootPath: root}, nil
			}
			close(scan3Started)
			return scanner.ScanResult{ScanID: id, RootPath: root, TotalFiles: 9}, nil
		}}
	}

	out1 := make(chan scanner.ScanResult, 1)
	out2 := make(chan scanner.ScanResult, 1)
	out3 := make(chan scanner.ScanResult, 1)

	go func() {
		r, _ := svc.ScanPath(dir)
		out1 <- r
	}()
	<-scan1Started

	go func() {
		r, _ := svc.ScanPath(dir)
		out2 <- r
	}()
	<-scan1Canceled

	// Wait until scan 2 is registered as active (ScanID == 2) without sleeping.
	deadline := time.Now().Add(5 * time.Second)
	for {
		svc.mu.Lock()
		activeID := uint64(0)
		if svc.active != nil {
			activeID = svc.active.id
		}
		svc.mu.Unlock()
		if activeID == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for scan 2 to become active")
		}
		runtime.Gosched()
	}

	go func() {
		r, _ := svc.ScanPath(dir)
		out3 <- r
	}()

	// Wait until scan 3 replaces scan 2 as active.
	deadline = time.Now().Add(5 * time.Second)
	for {
		svc.mu.Lock()
		activeID := uint64(0)
		if svc.active != nil {
			activeID = svc.active.id
		}
		svc.mu.Unlock()
		if activeID == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for scan 3 to become active")
		}
		runtime.Gosched()
	}

	close(allowScan1Exit)
	r1 := <-out1
	r2 := <-out2
	<-scan3Started
	r3 := <-out3

	if !r1.Canceled || r1.ScanID != 1 {
		t.Errorf("scan 1 = %+v, want ID=1 Canceled=true", r1)
	}
	if !r2.Canceled || r2.ScanID != 2 || scan2Ran.Load() {
		t.Errorf("scan 2 = %+v ran=%v, want ID=2 Canceled=true ran=false", r2, scan2Ran.Load())
	}
	if r3.Canceled || r3.ScanID != 3 || r3.TotalFiles != 9 {
		t.Errorf("scan 3 = %+v, want ID=3 Canceled=false TotalFiles=9", r3)
	}
	if callNum.Load() != 2 {
		t.Errorf("expected scannerFactory called only for scans 1 and 3, got %d", callNum.Load())
	}
}

func TestAppCancelScanIdleAndRepeated(t *testing.T) {
	svc := New(nil)
	svc.CancelScan()
	svc.CancelScan()
}

func openAppTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Options{
		Path:          filepath.Join(t.TempDir(), "app.db"),
		BatchSize:     5,
		ChannelBuffer: 64,
	})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func writeTestFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestAppScanPathPersistsCompleteHierarchyAndQueries(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "dev", "main.go"), 300)
	writeTestFile(t, filepath.Join(root, "media", "clip.mp4"), 1200)
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	st := openAppTestStore(t)
	svc := NewWithStore(nil, st)
	attachTestAuth(t, svc, true)

	res, err := svc.ScanPath(root)
	if err != nil {
		t.Fatalf("ScanPath: %v", err)
	}
	if res.PersistedScanID <= 0 {
		t.Fatalf("expected positive PersistedScanID, got %d", res.PersistedScanID)
	}
	if res.TotalFiles != 2 || res.TotalDirs != 3 || res.TotalBytes != 1500 {
		t.Fatalf("unexpected scan totals: %+v", res)
	}

	hist, err := svc.GetScanHistory(10, 0)
	if err != nil || hist.Page.Total != 1 || hist.Items[0].Status != store.ScanStatusCompleted {
		t.Fatalf("GetScanHistory: %+v err=%v", hist, err)
	}

	sum, err := svc.GetScanSummary(res.PersistedScanID)
	if err != nil {
		t.Fatalf("GetScanSummary: %v", err)
	}
	if sum.Scan.TotalBytes != 1500 || sum.Scan.RuntimeScanID != res.ScanID {
		t.Fatalf("unexpected summary scan: %+v", sum.Scan)
	}

	rootChildren, err := svc.GetDirectoryChildren(store.DirectoryChildrenRequest{
		ScanID: res.PersistedScanID,
		Limit:  20,
		SortBy: store.SortBySize,
	})
	if err != nil {
		t.Fatalf("GetDirectoryChildren(root): %v", err)
	}
	if rootChildren.Parent == nil || rootChildren.Parent.SizeBytes != 1500 {
		t.Fatalf("unexpected root entry: %+v", rootChildren.Parent)
	}
	if len(rootChildren.Directories) != 3 || rootChildren.Directories[0].Name != "media" || rootChildren.Directories[0].SizeBytes != 1200 {
		t.Fatalf("unexpected root directories: %+v", rootChildren.Directories)
	}

	devID := rootChildren.Directories[1].ID
	devChildren, err := svc.GetDirectoryChildren(store.DirectoryChildrenRequest{
		ScanID:   res.PersistedScanID,
		ParentID: &devID,
		Limit:    10,
	})
	if err != nil || len(devChildren.Files) != 1 || devChildren.Files[0].Name != "main.go" {
		t.Fatalf("GetDirectoryChildren(dev): %+v err=%v", devChildren, err)
	}

	q, err := svc.QueryFiles(store.FileQueryRequest{
		ScanID:   res.PersistedScanID,
		Category: store.CategoryVideos,
	})
	if err != nil || q.Page.Total != 1 || q.Items[0].Name != "clip.mp4" {
		t.Fatalf("QueryFiles(Videos): %+v err=%v", q, err)
	}

	top, err := svc.GetLargestFiles(res.PersistedScanID, 1)
	if err != nil || len(top) != 1 || top[0].Name != "clip.mp4" {
		t.Fatalf("GetLargestFiles: %+v err=%v", top, err)
	}

	cats, err := svc.GetCategoryStats(res.PersistedScanID)
	if err != nil || len(cats) != 2 {
		t.Fatalf("GetCategoryStats: %+v err=%v", cats, err)
	}

	exts, err := svc.GetExtensionStats(res.PersistedScanID)
	if err != nil || len(exts) != 2 {
		t.Fatalf("GetExtensionStats: %+v err=%v", exts, err)
	}
}

func TestAppScanPathCancelledPersistsCancelledStatus(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 10; i++ {
		writeTestFile(t, filepath.Join(root, "f"+string(rune('0'+i))+".txt"), 50)
	}

	st := openAppTestStore(t)
	var svc *App
	var once sync.Once
	svc = NewWithStore(func(p scanner.Progress) {
		once.Do(func() {
			svc.CancelScan()
		})
	}, st)
	attachTestAuth(t, svc, true)

	res, err := svc.ScanPath(root)
	if err != nil {
		t.Fatalf("ScanPath returned unexpected error on cancel: %v", err)
	}
	if !res.Canceled || res.PersistedScanID <= 0 {
		t.Fatalf("expected canceled persisted scan, got %+v", res)
	}

	sum, err := svc.GetScanSummary(res.PersistedScanID)
	if err != nil {
		t.Fatalf("GetScanSummary: %v", err)
	}
	if sum.Scan.Status != store.ScanStatusCancelled {
		t.Fatalf("persisted status = %q, want %q", sum.Scan.Status, store.ScanStatusCancelled)
	}
}

func TestAppShutdownFlushesActiveScanToStore(t *testing.T) {
	root := t.TempDir()
	st := openAppTestStore(t)

	scanStarted := make(chan struct{})
	allowExit := make(chan struct{})

	svc := NewWithStore(nil, st)
	attachTestAuth(t, svc, true)
	svc.scannerFactory = func(opts scanner.ScanOptions) scannerRunner {
		return stubRunner{scanFn: func(ctx context.Context, rootPath string) (scanner.ScanResult, error) {
			_ = opts.Sink.Emit(scanner.EntryEvent{
				Kind:       scanner.EntryOpenDir,
				Name:       "root",
				Path:       rootPath,
				RelPath:    ".",
				ModifiedAt: time.Now(),
				Inspected:  true,
			})
			_ = opts.Sink.Emit(scanner.EntryEvent{
				Kind:       scanner.EntryFile,
				Name:       "kept.bin",
				Path:       filepath.Join(rootPath, "kept.bin"),
				RelPath:    "kept.bin",
				Extension:  ".bin",
				Size:       400,
				ModifiedAt: time.Now(),
				Inspected:  true,
			})
			close(scanStarted)
			<-ctx.Done()
			<-allowExit
			_ = opts.Sink.Emit(scanner.EntryEvent{
				Kind:       scanner.EntryCloseDir,
				Name:       "root",
				Path:       rootPath,
				RelPath:    ".",
				Size:       400,
				ModifiedAt: time.Now(),
				Inspected:  true,
			})
			return scanner.ScanResult{
				ScanID:     opts.ScanID,
				RootPath:   rootPath,
				TotalFiles: 1,
				TotalBytes: 400,
				Canceled:   true,
			}, ctx.Err()
		}}
	}

	resCh := make(chan scanner.ScanResult, 1)
	go func() {
		r, _ := svc.ScanPath(root)
		resCh <- r
	}()
	<-scanStarted

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- svc.ServiceShutdown()
	}()

	close(allowExit)
	if err := <-shutdownDone; err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	res := <-resCh

	sum, err := st.GetScanSummary(context.Background(), res.PersistedScanID)
	if err != nil {
		t.Fatalf("GetScanSummary after shutdown: %v", err)
	}
	if sum.Scan.Status != store.ScanStatusCancelled {
		t.Fatalf("status after shutdown = %q, want cancelled", sum.Scan.Status)
	}
	files, err := st.QueryFiles(context.Background(), store.FileQueryRequest{ScanID: res.PersistedScanID})
	if err != nil || files.Page.Total != 1 || files.Items[0].Name != "kept.bin" {
		t.Fatalf("expected flushed partial file after shutdown, got %+v err=%v", files, err)
	}
}

func TestAppAuthGateBlocksUnauthenticatedAndPreservesLocalDataOnSignOut(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "doc.txt"), 100)
	st := openAppTestStore(t)
	svc := NewWithStore(nil, st)
	attachTestAuth(t, svc, false)

	if _, err := svc.ListDrives(); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("ListDrives should require auth, got %v", err)
	}
	if _, err := svc.ScanPath(root); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("ScanPath should require auth, got %v", err)
	}
	if _, err := svc.GetScanHistory(10, 0); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("GetScanHistory should require auth, got %v", err)
	}
	if _, err := svc.FindDuplicates(duplicates.FindRequest{ScanID: 1}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("FindDuplicates should require auth, got %v", err)
	}
	if _, err := svc.GetCleanupCandidates(1, 10); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("GetCleanupCandidates should require auth, got %v", err)
	}

	// Sign in, run scan, sign out -> local SQLite index must survive.
	if _, err := svc.SignIn("tester@example.com", "secret123"); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	res, err := svc.ScanPath(root)
	if err != nil || res.PersistedScanID <= 0 {
		t.Fatalf("ScanPath after SignIn failed: %+v err=%v", res, err)
	}
	if _, err := svc.SignOut(); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if _, err := svc.GetScanHistory(10, 0); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("GetScanHistory after SignOut should be blocked, got %v", err)
	}
	// Verify local SQLite data is still intact after sign-out.
	hist, err := st.GetScanHistory(context.Background(), 10, 0)
	if err != nil || hist.Page.Total != 1 {
		t.Fatalf("local SQLite scan history should survive SignOut, got %+v err=%v", hist, err)
	}
}
