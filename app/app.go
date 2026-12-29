package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"storage-pilot/internal/auth"
	"storage-pilot/internal/cleanup"
	"storage-pilot/internal/drives"
	"storage-pilot/internal/duplicates"
	"storage-pilot/internal/platform"
	"storage-pilot/internal/scanner"
	"storage-pilot/internal/store"
)

// ErrAppShuttingDown is returned when an operation is requested after shutdown begins.
var ErrAppShuttingDown = errors.New("application is shutting down")

// ErrStoreUnavailable is returned when a query is invoked before the local index is open.
var ErrStoreUnavailable = errors.New("storage index is not available")

// Callbacks wires backend events into the Wails application event bus.
type Callbacks struct {
	OnScanProgress      func(scanner.Progress)
	OnDuplicateProgress func(duplicates.Progress)
	OnAuthState         func(auth.State)
}

type scannerRunner interface {
	Scan(ctx context.Context, root string) (scanner.ScanResult, error)
}

type activeOp struct {
	id     uint64
	cancel context.CancelFunc
	done   chan struct{}
}

// App exposes StoragePilot backend capabilities as a Wails v3 service.
type App struct {
	mu                  sync.Mutex
	appCtx              context.Context
	shuttingDown        bool
	nextScanID          uint64
	active              *activeOp
	activeDup           *activeOp
	nextDupID           uint64
	wg                  sync.WaitGroup
	onProgress          func(scanner.Progress)
	onDuplicateProgress func(duplicates.Progress)
	onAuthState         func(auth.State)
	scannerFactory      func(scanner.ScanOptions) scannerRunner
	store               *store.Store
	ownsStore           bool
	cleanupSvc          *cleanup.Service
	authMgr             *auth.Manager
}

// New creates a new StoragePilot application service.
// Preserved for compatibility; prefer NewWithCallbacks to receive duplicate and auth events.
func New(onProgress func(scanner.Progress)) *App {
	return NewWithCallbacks(Callbacks{OnScanProgress: onProgress})
}

// NewWithCallbacks creates an App service with full event callback wiring.
func NewWithCallbacks(cb Callbacks) *App {
	return &App{
		appCtx:              context.Background(),
		onProgress:          cb.OnScanProgress,
		onDuplicateProgress: cb.OnDuplicateProgress,
		onAuthState:         cb.OnAuthState,
		scannerFactory: func(opts scanner.ScanOptions) scannerRunner {
			return scanner.New(opts)
		},
	}
}

// NewWithStore creates an App service bound to an existing caller-managed Store.
func NewWithStore(onProgress func(scanner.Progress), st *store.Store) *App {
	a := New(onProgress)
	a.store = st
	a.ownsStore = false
	if st != nil {
		a.cleanupSvc = cleanup.New(st)
	}
	return a
}

// ServiceStartup captures the Wails application context, initializes the local
// SQLite storage index, and initializes the Supabase Auth manager.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.mu.Lock()
	a.appCtx = ctx
	a.shuttingDown = false
	existingStore := a.store
	existingAuth := a.authMgr
	onAuthState := a.onAuthState
	a.mu.Unlock()

	if existingAuth == nil {
		var provider auth.Provider
		var grace = auth.DefaultOfflineGrace
		if cfg, err := auth.LoadConfig(); err == nil {
			if p, pErr := auth.NewSupabaseProvider(cfg, nil); pErr == nil {
				provider = p
				grace = cfg.OfflineGrace
			}
		}
		mgr := auth.NewManager(provider, auth.NewKeyringSessionStore(), grace, onAuthState)
		a.mu.Lock()
		if a.authMgr == nil {
			a.authMgr = mgr
		}
		a.mu.Unlock()
	}

	if existingStore == nil {
		st, err := store.Open(ctx, store.Options{})
		if err != nil {
			return fmt.Errorf("initialize storage index: %w", err)
		}

		a.mu.Lock()
		if a.store == nil && !a.shuttingDown {
			a.store = st
			a.ownsStore = true
			a.cleanupSvc = cleanup.New(st)
			a.mu.Unlock()
		} else {
			a.mu.Unlock()
			return st.Close()
		}
	}

	// Best-effort session restore from OS keyring on startup (never blocks launch on missing config/offline).
	if a.authMgr != nil {
		_, _ = a.authMgr.RestoreSession(ctx)
	}
	return nil
}

// ServiceShutdown cancels active scans and duplicate runs, waits for pending
// database writes to flush, and closes the local SQLite database if owned by App.
func (a *App) ServiceShutdown() error {
	a.mu.Lock()
	a.shuttingDown = true
	active := a.active
	activeDup := a.activeDup
	st := a.store
	ownsStore := a.ownsStore
	if ownsStore {
		a.store = nil
		a.ownsStore = false
	}
	a.mu.Unlock()

	if active != nil {
		active.cancel()
	}
	if activeDup != nil {
		activeDup.cancel()
	}
	a.wg.Wait()

	if st != nil && ownsStore {
		return st.Close()
	}
	return nil
}

// ============================================================================
// Authentication API
// ============================================================================

// SignUp registers a new user account via Supabase Auth.
func (a *App) SignUp(email, password string) (auth.SignUpResult, error) {
	mgr, ctx := a.getAuthManagerAndContext()
	return mgr.SignUp(ctx, email, password)
}

// SignIn authenticates a user with email and password via Supabase Auth.
func (a *App) SignIn(email, password string) (auth.State, error) {
	mgr, ctx := a.getAuthManagerAndContext()
	return mgr.SignIn(ctx, email, password)
}

// SignOut revokes the session and clears the OS keyring entry.
// Local SQLite scan history and metadata are preserved.
func (a *App) SignOut() (auth.State, error) {
	mgr, ctx := a.getAuthManagerAndContext()
	return mgr.SignOut(ctx)
}

// GetAuthState returns the current safe authentication state (no raw tokens).
func (a *App) GetAuthState() auth.State {
	mgr, _ := a.getAuthManagerAndContext()
	return mgr.GetState()
}

// RestoreSession loads and validates/refreshes a stored session from the OS keyring.
func (a *App) RestoreSession() (auth.State, error) {
	mgr, ctx := a.getAuthManagerAndContext()
	return mgr.RestoreSession(ctx)
}

// RequestPasswordReset triggers a Supabase password recovery email.
func (a *App) RequestPasswordReset(email string) error {
	mgr, ctx := a.getAuthManagerAndContext()
	return mgr.RequestPasswordReset(ctx, email)
}

func (a *App) getAuthManagerAndContext() (*auth.Manager, context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.authMgr == nil {
		var provider auth.Provider
		grace := auth.DefaultOfflineGrace
		if cfg, err := auth.LoadConfig(); err == nil {
			if p, pErr := auth.NewSupabaseProvider(cfg, nil); pErr == nil {
				provider = p
				grace = cfg.OfflineGrace
			}
		}
		a.authMgr = auth.NewManager(provider, auth.NewKeyringSessionStore(), grace, a.onAuthState)
	}
	ctx := a.appCtx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.authMgr, ctx
}

func (a *App) requireAuth() error {
	mgr, ctx := a.getAuthManagerAndContext()
	return mgr.EnsureAuthenticated(ctx)
}

// ============================================================================
// Drives & Filesystem Scanning API (Protected)
// ============================================================================

// ListDrives returns all accessible logical drives and mounted volumes.
func (a *App) ListDrives() ([]drives.DriveInfo, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	return drives.List()
}

// OpenInFileManager reveals a file or opens a directory in the OS file manager.
func (a *App) OpenInFileManager(path string) error {
	if err := a.requireAuth(); err != nil {
		return err
	}
	return platform.OpenInFileManager(path)
}

// ScanPath validates path and recursively scans it, streaming discovered metadata
// into the local SQLite storage index when available.
// If another scan is already running, the previous scan is explicitly canceled
// and waited on before the new scan begins so scans never overlap.
func (a *App) ScanPath(path string) (scanner.ScanResult, error) {
	if err := a.requireAuth(); err != nil {
		return scanner.ScanResult{}, err
	}

	startedAt := time.Now()
	cleanRoot, err := scanner.ValidateRootPath(path)
	if err != nil {
		return scanner.ScanResult{
			RootPath:    path,
			StartedAt:   startedAt,
			CompletedAt: time.Now(),
		}, err
	}

	a.mu.Lock()
	if a.shuttingDown {
		a.mu.Unlock()
		return scanner.ScanResult{
			RootPath:    cleanRoot,
			StartedAt:   startedAt,
			CompletedAt: time.Now(),
		}, ErrAppShuttingDown
	}

	a.nextScanID++
	scanID := a.nextScanID

	var prevDone chan struct{}
	if a.active != nil {
		a.active.cancel()
		prevDone = a.active.done
	}

	baseCtx := a.appCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	scanCtx, cancel := context.WithCancel(baseCtx)
	current := &activeOp{
		id:     scanID,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	a.active = current
	a.wg.Add(1)
	progressHandler := a.onProgress
	factory := a.scannerFactory
	st := a.store
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		if a.active == current {
			a.active = nil
		}
		a.mu.Unlock()
		close(current.done)
		a.wg.Done()
	}()

	if prevDone != nil {
		<-prevDone
	}

	if scanCtx.Err() != nil {
		return scanner.ScanResult{
			ScanID:       scanID,
			RootPath:     cleanRoot,
			StartedAt:    startedAt,
			CompletedAt:  time.Now(),
			LargestFiles: make([]scanner.FileInfo, 0),
			LargestDirs:  make([]scanner.FileInfo, 0),
			Canceled:     true,
		}, nil
	}

	var writer *store.ScanWriter
	var sink scanner.EntrySink
	if st != nil {
		writer, err = st.BeginScan(scanCtx, scanID, cleanRoot, startedAt)
		if err != nil {
			return scanner.ScanResult{
				ScanID:       scanID,
				RootPath:     cleanRoot,
				StartedAt:    startedAt,
				CompletedAt:  time.Now(),
				LargestFiles: make([]scanner.FileInfo, 0),
				LargestDirs:  make([]scanner.FileInfo, 0),
			}, fmt.Errorf("begin persisted scan: %w", err)
		}
		sink = &scanSinkAdapter{writer: writer}
	}

	if factory == nil {
		factory = func(opts scanner.ScanOptions) scannerRunner {
			return scanner.New(opts)
		}
	}

	s := factory(scanner.ScanOptions{
		ScanID:           scanID,
		TopN:             scanner.DefaultTopN,
		ProgressInterval: scanner.DefaultProgressInterval,
		OnProgress:       progressHandler,
		Sink:             sink,
	})

	result, err := s.Scan(scanCtx, cleanRoot)
	result.ScanID = scanID

	if writer != nil {
		status := store.ScanStatusCompleted
		errMsg := ""
		if writer.Err() != nil {
			status = store.ScanStatusFailed
			errMsg = writer.Err().Error()
		} else if err != nil && !errors.Is(err, context.Canceled) {
			status = store.ScanStatusFailed
			errMsg = err.Error()
		} else if result.Canceled || errors.Is(err, context.Canceled) {
			status = store.ScanStatusCancelled
		}

		completedAt := result.CompletedAt
		if completedAt.IsZero() {
			completedAt = time.Now()
		}
		finishErr := writer.Finish(store.ScanFinish{
			Status:       status,
			CompletedAt:  completedAt,
			TotalFiles:   result.TotalFiles,
			TotalDirs:    result.TotalDirs,
			TotalBytes:   result.TotalBytes,
			ErrorCount:   result.FailedPaths,
			ErrorMessage: errMsg,
		})
		result.PersistedScanID = writer.ScanID()
		if finishErr != nil {
			return result, fmt.Errorf("finalize persisted scan: %w", finishErr)
		}
	}

	if err != nil && errors.Is(err, context.Canceled) {
		return result, nil
	}
	return result, err
}

// CancelScan cancels the currently active filesystem scan, if any.
func (a *App) CancelScan() {
	a.mu.Lock()
	active := a.active
	a.mu.Unlock()
	if active != nil {
		active.cancel()
	}
}

// ============================================================================
// Filesystem Browsing & Analysis API (Protected)
// ============================================================================

// GetScanHistory returns paginated persisted scan history ordered newest first.
func (a *App) GetScanHistory(limit, offset int) (store.ScanHistoryPage, error) {
	if err := a.requireAuth(); err != nil {
		return store.ScanHistoryPage{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.ScanHistoryPage{}, err
	}
	return st.GetScanHistory(ctx, limit, offset)
}

// GetScanSummary returns summary metrics, category stats, and extension stats for a scan.
func (a *App) GetScanSummary(scanID int64) (store.ScanSummary, error) {
	if err := a.requireAuth(); err != nil {
		return store.ScanSummary{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.ScanSummary{}, err
	}
	return st.GetScanSummary(ctx, scanID)
}

// GetDirectoryChildren returns paginated direct child directories and files.
func (a *App) GetDirectoryChildren(req store.DirectoryChildrenRequest) (store.DirectoryChildrenPage, error) {
	if err := a.requireAuth(); err != nil {
		return store.DirectoryChildrenPage{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.DirectoryChildrenPage{}, err
	}
	return st.GetDirectoryChildren(ctx, req)
}

// QueryFiles returns paginated files matching parameterized filters and whitelisted sorting.
func (a *App) QueryFiles(req store.FileQueryRequest) (store.FileQueryPage, error) {
	if err := a.requireAuth(); err != nil {
		return store.FileQueryPage{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.FileQueryPage{}, err
	}
	return st.QueryFiles(ctx, req)
}

// GetLargestFiles returns the top-N largest files for a scan from the SQLite index.
func (a *App) GetLargestFiles(scanID int64, limit int) ([]store.EntryRecord, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return nil, err
	}
	return st.GetLargestFiles(ctx, scanID, limit)
}

// GetCategoryStats returns aggregated category statistics for a scan.
func (a *App) GetCategoryStats(scanID int64) ([]store.CategoryStat, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return nil, err
	}
	return st.GetCategoryStats(ctx, scanID)
}

// GetExtensionStats returns aggregated extension statistics for a scan.
func (a *App) GetExtensionStats(scanID int64) ([]store.ExtensionStat, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return nil, err
	}
	return st.GetExtensionStats(ctx, scanID)
}

// GetEmptyDirectories returns paginated empty inspected directories for a scan.
func (a *App) GetEmptyDirectories(scanID int64, limit, offset int) (store.FileQueryPage, error) {
	if err := a.requireAuth(); err != nil {
		return store.FileQueryPage{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.FileQueryPage{}, err
	}
	return st.GetEmptyDirectories(ctx, scanID, limit, offset)
}

// ============================================================================
// Duplicate Detection API (Protected)
// ============================================================================

// FindDuplicates runs staged duplicate detection over an existing persisted scan.
func (a *App) FindDuplicates(req duplicates.FindRequest) (duplicates.FindResult, error) {
	if err := a.requireAuth(); err != nil {
		return duplicates.FindResult{}, err
	}
	st, baseCtx, err := a.getStoreAndContext()
	if err != nil {
		return duplicates.FindResult{}, err
	}

	a.mu.Lock()
	if a.shuttingDown {
		a.mu.Unlock()
		return duplicates.FindResult{}, ErrAppShuttingDown
	}
	a.nextDupID++
	opID := a.nextDupID
	var prevDone chan struct{}
	if a.activeDup != nil {
		a.activeDup.cancel()
		prevDone = a.activeDup.done
	}
	dupCtx, cancel := context.WithCancel(baseCtx)
	current := &activeOp{id: opID, cancel: cancel, done: make(chan struct{})}
	a.activeDup = current
	a.wg.Add(1)
	progressFn := a.onDuplicateProgress
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		if a.activeDup == current {
			a.activeDup = nil
		}
		a.mu.Unlock()
		close(current.done)
		a.wg.Done()
	}()

	if prevDone != nil {
		<-prevDone
	}
	if dupCtx.Err() != nil {
		return duplicates.FindResult{
			ScanID:   req.ScanID,
			Status:   store.ScanStatusCancelled,
			Canceled: true,
		}, nil
	}

	finder := duplicates.New(st, 0, progressFn)
	return finder.Find(dupCtx, req)
}

// CancelDuplicateScan cancels the currently running duplicate-detection job, if any.
func (a *App) CancelDuplicateScan() {
	a.mu.Lock()
	active := a.activeDup
	a.mu.Unlock()
	if active != nil {
		active.cancel()
	}
}

// GetDuplicateGroups returns paginated duplicate groups for a scan or specific run.
func (a *App) GetDuplicateGroups(scanID, runID int64, limit, offset int) (store.DuplicateGroupsPage, error) {
	if err := a.requireAuth(); err != nil {
		return store.DuplicateGroupsPage{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.DuplicateGroupsPage{}, err
	}
	return st.GetDuplicateGroups(ctx, scanID, runID, limit, offset)
}

// GetDuplicateGroupDetails returns one duplicate group and all its member files.
func (a *App) GetDuplicateGroupDetails(groupID int64) (store.DuplicateGroupDetails, error) {
	if err := a.requireAuth(); err != nil {
		return store.DuplicateGroupDetails{}, err
	}
	st, ctx, err := a.getStoreAndContext()
	if err != nil {
		return store.DuplicateGroupDetails{}, err
	}
	return st.GetDuplicateGroupDetails(ctx, groupID)
}

// ============================================================================
// Safe Cleanup API (Protected)
// ============================================================================

// GetCleanupCandidates discovers safe temp, cache, and empty-dir cleanup candidates.
func (a *App) GetCleanupCandidates(scanID int64, maxCandidates int) ([]cleanup.Candidate, error) {
	if err := a.requireAuth(); err != nil {
		return nil, err
	}
	svc, ctx, err := a.getCleanupServiceAndContext()
	if err != nil {
		return nil, err
	}
	return svc.DiscoverCandidates(ctx, scanID, maxCandidates)
}

// GetCleanupPreview validates requested targets and issues a time-limited confirmation token.
func (a *App) GetCleanupPreview(paths []string, category string) (cleanup.Preview, error) {
	if err := a.requireAuth(); err != nil {
		return cleanup.Preview{}, err
	}
	svc, ctx, err := a.getCleanupServiceAndContext()
	if err != nil {
		return cleanup.Preview{}, err
	}
	return svc.CreatePreview(ctx, paths, category)
}

// ConfirmCleanup executes a previewed cleanup after explicit user confirmation.
func (a *App) ConfirmCleanup(req cleanup.ConfirmRequest) (cleanup.Result, error) {
	if err := a.requireAuth(); err != nil {
		return cleanup.Result{}, err
	}
	svc, ctx, err := a.getCleanupServiceAndContext()
	if err != nil {
		return cleanup.Result{}, err
	}
	return svc.ConfirmCleanup(ctx, req)
}

// GetCleanupHistory returns paginated cleanup operation history.
func (a *App) GetCleanupHistory(limit, offset int) (store.CleanupHistoryPage, error) {
	if err := a.requireAuth(); err != nil {
		return store.CleanupHistoryPage{}, err
	}
	svc, ctx, err := a.getCleanupServiceAndContext()
	if err != nil {
		return store.CleanupHistoryPage{}, err
	}
	return svc.GetHistory(ctx, limit, offset)
}

// ============================================================================
// Internal Helpers
// ============================================================================

func (a *App) getStoreAndContext() (*store.Store, context.Context, error) {
	a.mu.Lock()
	st := a.store
	ctx := a.appCtx
	a.mu.Unlock()
	if st == nil {
		return nil, nil, ErrStoreUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return st, ctx, nil
}

func (a *App) getCleanupServiceAndContext() (*cleanup.Service, context.Context, error) {
	a.mu.Lock()
	svc := a.cleanupSvc
	st := a.store
	ctx := a.appCtx
	if svc == nil && st != nil {
		svc = cleanup.New(st)
		a.cleanupSvc = svc
	}
	a.mu.Unlock()
	if svc == nil {
		return nil, nil, ErrStoreUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return svc, ctx, nil
}

type scanSinkAdapter struct {
	writer *store.ScanWriter
}

func (s *scanSinkAdapter) Emit(ev scanner.EntryEvent) error {
	var kind store.EntryEventKind
	switch ev.Kind {
	case scanner.EntryOpenDir:
		kind = store.EntryEventOpenDir
	case scanner.EntryCloseDir:
		kind = store.EntryEventCloseDir
	case scanner.EntryFile:
		kind = store.EntryEventFile
	case scanner.EntryUninspectedDir:
		kind = store.EntryEventUninspectedDir
	default:
		return fmt.Errorf("unsupported scanner entry event kind: %d", ev.Kind)
	}
	return s.writer.Emit(store.EntryEvent{
		Kind:       kind,
		Name:       ev.Name,
		AbsPath:    ev.Path,
		RelPath:    ev.RelPath,
		Extension:  ev.Extension,
		SizeBytes:  ev.Size,
		ModifiedAt: ev.ModifiedAt,
		Mode:       ev.Mode,
		Inspected:  ev.Inspected,
	})
}
