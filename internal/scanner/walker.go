package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type dirFrame struct {
	path      string
	name      string
	modTime   time.Time
	size      int64
	isRoot    bool
	inspected bool
}

type progressSnapshot struct {
	currentPath string
	totalFiles  int64
	totalDirs   int64
	totalBytes  int64
	failedPaths int64
}

type walker struct {
	scanID           uint64
	root             string
	stack            []dirFrame
	largestFiles     *topNHeap
	largestDirs      *topNHeap
	totalFiles       int64
	totalDirs        int64
	totalBytes       int64
	failedPaths      int64
	errors           []string
	onProgress       func(Progress)
	progressInterval time.Duration
	sink             EntrySink
	sinkErr          error
	now              func() time.Time

	snapMu   sync.Mutex
	snap     progressSnapshot
	emitMu   sync.Mutex
	lastEmit time.Time
}

func newWalker(
	scanID uint64,
	root string,
	topN int,
	progressInterval time.Duration,
	onProgress func(Progress),
	sink EntrySink,
	now func() time.Time,
) *walker {
	if progressInterval <= 0 {
		progressInterval = DefaultProgressInterval
	}
	if now == nil {
		now = time.Now
	}
	return &walker{
		scanID:           scanID,
		root:             root,
		stack:            make([]dirFrame, 0, 16),
		largestFiles:     newTopNHeap(topN),
		largestDirs:      newTopNHeap(topN),
		onProgress:       onProgress,
		progressInterval: progressInterval,
		sink:             sink,
		now:              now,
		snap: progressSnapshot{
			currentPath: root,
		},
	}
}

func (w *walker) walk(ctx context.Context) error {
	var stopHeartbeat func()
	if w.onProgress != nil {
		// Emit an initial snapshot so listeners see the scan start immediately.
		w.emitForced(w.root)
		stopHeartbeat = w.startHeartbeat(ctx)
	}

	err := filepath.WalkDir(w.root, func(path string, d fs.DirEntry, walkErr error) error {
		return w.visit(ctx, path, d, walkErr)
	})

	// Flush all open directory frames so nested directory sizes propagate upward
	// and close-dir events reach the sink (even on cancellation).
	for len(w.stack) > 0 {
		w.popFrame()
	}

	// Stop the heartbeat before emitting the final event so counters remain
	// strictly monotonic and no callback fires after walk returns.
	if stopHeartbeat != nil {
		stopHeartbeat()
	}

	if err == nil && w.sinkErr != nil {
		err = w.sinkErr
	}

	if w.onProgress != nil {
		finalPath := ""
		if err == nil && ctx.Err() == nil {
			finalPath = w.root
		}
		w.emitForced(finalPath)
	}

	return err
}

func (w *walker) startHeartbeat(ctx context.Context) func() {
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	ticker := time.NewTicker(w.progressInterval)

	go func() {
		defer close(doneCh)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.emitIfDue()
			}
		}
	}()

	var once sync.Once
	return func() {
		once.Do(func() {
			close(stopCh)
			<-doneCh
		})
	}
}

func (w *walker) visit(ctx context.Context, path string, d fs.DirEntry, walkErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.sinkErr != nil {
		return w.sinkErr
	}

	if walkErr != nil {
		if path == w.root {
			w.recordError(path, walkErr)
			return fmt.Errorf("%w: %w", ErrInaccessiblePath, walkErr)
		}
		// filepath.WalkDir invokes the callback a second time for a directory
		// when os.ReadDir fails; that directory is already on top of the stack.
		if d != nil && len(w.stack) > 0 && w.stack[len(w.stack)-1].path == path {
			w.stack[len(w.stack)-1].inspected = false
			w.recordError(path, walkErr)
			return fs.SkipDir
		}
		w.unwindToParent(path)
		if w.sinkErr != nil {
			return w.sinkErr
		}
		w.recordError(path, walkErr)
		if d != nil {
			if d.IsDir() {
				if err := w.emitEntry(EntryEvent{
					Kind:      EntryUninspectedDir,
					Name:      d.Name(),
					Path:      path,
					RelPath:   w.relPath(path),
					Mode:      uint32(d.Type()),
					Inspected: false,
				}); err != nil {
					return err
				}
				return fs.SkipDir
			}
			name := d.Name()
			if err := w.emitEntry(EntryEvent{
				Kind:      EntryFile,
				Name:      name,
				Path:      path,
				RelPath:   w.relPath(path),
				Extension: strings.ToLower(filepath.Ext(name)),
				Mode:      uint32(d.Type()),
				Inspected: false,
			}); err != nil {
				return err
			}
		}
		return nil
	}

	if path != w.root {
		w.unwindToParent(path)
		if w.sinkErr != nil {
			return w.sinkErr
		}
	}

	entryType := d.Type()

	// Never follow symbolic links, Windows junctions, or irregular entries.
	if entryType&fs.ModeSymlink != 0 {
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	if entryType&fs.ModeIrregular != 0 {
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}

	if d.IsDir() {
		return w.handleDir(path, d)
	}

	// Skip non-regular special entries such as sockets, pipes, and devices.
	if entryType&(fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket|fs.ModeCharDevice) != 0 {
		return nil
	}

	if err := w.handleFile(path, d); err != nil {
		return err
	}
	w.updateSnapshot(path)
	w.emitIfDue()
	return nil
}

func (w *walker) handleDir(path string, d fs.DirEntry) error {
	var modTime time.Time
	var mode uint32
	if info, err := d.Info(); err == nil {
		modTime = info.ModTime()
		mode = uint32(info.Mode())
	} else {
		w.recordError(path, err)
		if path == w.root {
			return fmt.Errorf("%w: %w", ErrInaccessiblePath, err)
		}
		if emitErr := w.emitEntry(EntryEvent{
			Kind:      EntryUninspectedDir,
			Name:      d.Name(),
			Path:      path,
			RelPath:   w.relPath(path),
			Mode:      uint32(d.Type()),
			Inspected: false,
		}); emitErr != nil {
			return emitErr
		}
		return fs.SkipDir
	}

	isRoot := path == w.root
	name := d.Name()
	if isRoot && (name == "" || name == ".") {
		name = path
	}
	w.stack = append(w.stack, dirFrame{
		path:      path,
		name:      name,
		modTime:   modTime,
		isRoot:    isRoot,
		inspected: true,
	})
	if err := w.emitEntry(EntryEvent{
		Kind:       EntryOpenDir,
		Name:       name,
		Path:       path,
		RelPath:    w.relPath(path),
		Size:       0,
		ModifiedAt: modTime,
		Mode:       mode,
		Inspected:  true,
	}); err != nil {
		return err
	}
	if !isRoot {
		w.totalDirs++
	}
	w.updateSnapshot(path)
	w.emitIfDue()
	return nil
}

func (w *walker) handleFile(path string, d fs.DirEntry) error {
	name := d.Name()
	ext := strings.ToLower(filepath.Ext(name))
	info, err := d.Info()
	if err != nil {
		w.recordError(path, err)
		return w.emitEntry(EntryEvent{
			Kind:      EntryFile,
			Name:      name,
			Path:      path,
			RelPath:   w.relPath(path),
			Extension: ext,
			Mode:      uint32(d.Type()),
			Inspected: false,
		})
	}

	size := info.Size()
	if size < 0 {
		size = 0
	}
	modTime := info.ModTime()

	w.totalFiles++
	w.totalBytes += size
	if len(w.stack) > 0 {
		w.stack[len(w.stack)-1].size += size
	}

	w.largestFiles.consider(FileInfo{
		Name:       name,
		Path:       path,
		Extension:  ext,
		Size:       size,
		ModifiedAt: modTime,
		IsDir:      false,
	})

	return w.emitEntry(EntryEvent{
		Kind:       EntryFile,
		Name:       name,
		Path:       path,
		RelPath:    w.relPath(path),
		Extension:  ext,
		Size:       size,
		ModifiedAt: modTime,
		Mode:       uint32(info.Mode()),
		Inspected:  true,
	})
}

func (w *walker) unwindToParent(path string) {
	parentDir := filepath.Dir(path)
	for len(w.stack) > 1 && w.stack[len(w.stack)-1].path != parentDir {
		w.popFrame()
	}
}

func (w *walker) popFrame() {
	n := len(w.stack)
	if n == 0 {
		return
	}
	frame := w.stack[n-1]
	w.stack = w.stack[:n-1]

	if len(w.stack) > 0 {
		w.stack[len(w.stack)-1].size += frame.size
	}

	if !frame.isRoot {
		w.largestDirs.consider(FileInfo{
			Name:       frame.name,
			Path:       frame.path,
			Size:       frame.size,
			ModifiedAt: frame.modTime,
			IsDir:      true,
		})
	}

	_ = w.emitEntry(EntryEvent{
		Kind:       EntryCloseDir,
		Name:       frame.name,
		Path:       frame.path,
		RelPath:    w.relPath(frame.path),
		Size:       frame.size,
		ModifiedAt: frame.modTime,
		Inspected:  frame.inspected,
	})
}

func (w *walker) emitEntry(ev EntryEvent) error {
	if w.sink == nil {
		return nil
	}
	if w.sinkErr != nil {
		return w.sinkErr
	}
	if err := w.sink.Emit(ev); err != nil {
		w.sinkErr = err
		return err
	}
	return nil
}

func (w *walker) relPath(absPath string) string {
	rel, err := filepath.Rel(w.root, absPath)
	if err != nil {
		return filepath.Base(absPath)
	}
	return filepath.ToSlash(rel)
}

func (w *walker) recordError(path string, err error) {
	w.failedPaths++
	if len(w.errors) < MaxRecordedErrors {
		w.errors = append(w.errors, fmt.Sprintf("%s: %v", path, err))
	}
	w.updateSnapshot(path)
}

func (w *walker) updateSnapshot(currentPath string) {
	if w.onProgress == nil {
		return
	}
	w.snapMu.Lock()
	if currentPath != "" {
		w.snap.currentPath = currentPath
	}
	w.snap.totalFiles = w.totalFiles
	w.snap.totalDirs = w.totalDirs
	w.snap.totalBytes = w.totalBytes
	w.snap.failedPaths = w.failedPaths
	w.snapMu.Unlock()
}

func (w *walker) readSnapshot(pathOverride string) progressSnapshot {
	w.snapMu.Lock()
	s := w.snap
	w.snapMu.Unlock()
	if pathOverride != "" {
		s.currentPath = pathOverride
	} else if s.currentPath == "" {
		s.currentPath = w.root
	}
	return s
}

func (w *walker) emitIfDue() {
	if w.onProgress == nil {
		return
	}
	w.emitMu.Lock()
	defer w.emitMu.Unlock()

	now := w.now()
	if !w.lastEmit.IsZero() && now.Sub(w.lastEmit) < w.progressInterval {
		return
	}
	w.lastEmit = now
	s := w.readSnapshot("")
	w.onProgress(Progress{
		ScanID:      w.scanID,
		CurrentPath: s.currentPath,
		TotalFiles:  s.totalFiles,
		TotalDirs:   s.totalDirs,
		TotalBytes:  s.totalBytes,
		FailedPaths: s.failedPaths,
	})
}

func (w *walker) emitForced(pathOverride string) {
	if w.onProgress == nil {
		return
	}
	w.emitMu.Lock()
	defer w.emitMu.Unlock()

	w.lastEmit = w.now()
	s := w.readSnapshot(pathOverride)
	w.onProgress(Progress{
		ScanID:      w.scanID,
		CurrentPath: s.currentPath,
		TotalFiles:  s.totalFiles,
		TotalDirs:   s.totalDirs,
		TotalBytes:  s.totalBytes,
		FailedPaths: s.failedPaths,
	})
}

func (w *walker) finalize(res *ScanResult) {
	res.ScanID = w.scanID
	res.TotalFiles = w.totalFiles
	res.TotalDirs = w.totalDirs
	res.TotalBytes = w.totalBytes
	res.FailedPaths = w.failedPaths
	res.LargestFiles = w.largestFiles.sortedDesc()
	res.LargestDirs = w.largestDirs.sortedDesc()
	if len(w.errors) > 0 {
		res.Errors = w.errors
	}
}
