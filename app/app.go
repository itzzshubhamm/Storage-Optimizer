package app

import (
	"context"
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"storage-pilot/internal/drives"
	"storage-pilot/internal/scanner"
)

// App exposes StoragePilot backend capabilities as a Wails v3 service.
type App struct {
	mu         sync.Mutex
	appCtx     context.Context
	cancelScan context.CancelFunc
	onProgress func(scanner.Progress)
}

// New creates a new StoragePilot application service.
// The optional onProgress callback receives scan progress updates.
func New(onProgress func(scanner.Progress)) *App {
	return &App{
		appCtx:     context.Background(),
		onProgress: onProgress,
	}
}

// ServiceStartup captures the Wails application context on startup.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.appCtx = ctx
	return nil
}

// ServiceShutdown cancels any active scan when the application shuts down.
func (a *App) ServiceShutdown() error {
	a.CancelScan()
	return nil
}

// ListDrives returns all accessible logical drives on the system.
func (a *App) ListDrives() ([]drives.DriveInfo, error) {
	return drives.List()
}

// ScanPath recursively scans the provided directory or drive path.
func (a *App) ScanPath(path string) (scanner.ScanResult, error) {
	a.mu.Lock()
	if a.cancelScan != nil {
		a.cancelScan()
	}
	baseCtx := a.appCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	scanCtx, cancel := context.WithCancel(baseCtx)
	a.cancelScan = cancel
	progressHandler := a.onProgress
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		a.cancelScan = nil
		a.mu.Unlock()
	}()

	s := scanner.New(scanner.ScanOptions{
		TopN:       scanner.DefaultTopN,
		OnProgress: progressHandler,
	})

	result, err := s.Scan(scanCtx, path)
	if err != nil && errors.Is(err, context.Canceled) {
		return result, nil
	}
	return result, err
}

// CancelScan cancels an in-progress filesystem scan, if any.
func (a *App) CancelScan() {
	a.mu.Lock()
	cancel := a.cancelScan
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
