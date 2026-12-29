package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

// EntryEventKind identifies a streaming filesystem event emitted during a scan.
type EntryEventKind uint8

const (
	// EntryEventOpenDir opens a directory frame on the writer's DFS stack.
	EntryEventOpenDir EntryEventKind = iota + 1
	// EntryEventCloseDir closes the current directory frame and updates its aggregated size.
	EntryEventCloseDir
	// EntryEventFile inserts a file entry beneath the current directory frame.
	EntryEventFile
	// EntryEventUninspectedDir inserts a directory entry that could not be entered or inspected.
	EntryEventUninspectedDir
)

// EntryEvent carries metadata for one streamed file or directory operation.
type EntryEvent struct {
	Kind       EntryEventKind
	Name       string
	AbsPath    string
	RelPath    string
	Extension  string
	SizeBytes  int64
	ModifiedAt time.Time
	Mode       uint32
	Inspected  bool
}

// ScanFinish holds the final status and totals persisted when a scan ends.
type ScanFinish struct {
	Status       string
	CompletedAt  time.Time
	TotalFiles   int64
	TotalDirs    int64
	TotalBytes   int64
	ErrorCount   int64
	ErrorMessage string
}

type dirStackItem struct {
	id   int64
	path string
}

type dirSizeUpdate struct {
	id        int64
	sizeBytes int64
	inspected bool
}

type statAcc struct {
	count int64
	bytes int64
}

// ScanWriter streams scan entries into SQLite using bounded in-memory batching
// on a single dedicated writer goroutine.
type ScanWriter struct {
	store     *Store
	scanID    int64
	startedAt time.Time
	batchSize int

	eventsCh chan EntryEvent
	failedCh chan struct{}
	doneCh   chan struct{}

	failOnce sync.Once
	errMu    sync.RWMutex
	writeErr error

	finishOnce sync.Once
	finishErr  error
}

// BeginScan inserts a new running scan row and starts a bounded batch writer.
func (s *Store) BeginScan(ctx context.Context, runtimeScanID uint64, rootPath string, startedAt time.Time) (*ScanWriter, error) {
	if err := s.checkOpen(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}

	res, err := s.writeDB.ExecContext(
		ctx,
		`INSERT INTO scans (runtime_scan_id, root_path, status, started_at) VALUES (?, ?, ?, ?)`,
		runtimeScanID,
		rootPath,
		ScanStatusRunning,
		formatTime(startedAt),
	)
	if err != nil {
		return nil, fmt.Errorf("insert scan row: %w", err)
	}
	scanID, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("read inserted scan id: %w", err)
	}

	w := &ScanWriter{
		store:     s,
		scanID:    scanID,
		startedAt: startedAt,
		batchSize: s.batchSize,
		eventsCh:  make(chan EntryEvent, s.channelBuffer),
		failedCh:  make(chan struct{}),
		doneCh:    make(chan struct{}),
	}

	go w.run()
	return w, nil
}

// ScanID returns the permanent database scan ID.
func (w *ScanWriter) ScanID() int64 {
	return w.scanID
}

// Emit enqueues an entry event for batched persistence.
// It returns an error immediately if the background writer has failed.
func (w *ScanWriter) Emit(ev EntryEvent) error {
	if err := w.Err(); err != nil {
		return err
	}
	select {
	case w.eventsCh <- ev:
		return nil
	case <-w.failedCh:
		return w.Err()
	}
}

// Err returns the first background write error encountered, if any.
func (w *ScanWriter) Err() error {
	w.errMu.RLock()
	err := w.writeErr
	w.errMu.RUnlock()
	return err
}

func (w *ScanWriter) setErr(err error) {
	if err == nil {
		return
	}
	w.errMu.Lock()
	if w.writeErr == nil {
		w.writeErr = err
	}
	w.errMu.Unlock()
	w.failOnce.Do(func() {
		close(w.failedCh)
	})
}

// Finish closes the event stream, waits for all buffered batches to flush,
// persists category/extension aggregates, and updates the scan status row.
// Even if the scan was cancelled, already-queued entries are flushed using a
// non-cancelled background context.
func (w *ScanWriter) Finish(summary ScanFinish) error {
	w.finishOnce.Do(func() {
		close(w.eventsCh)
		<-w.doneCh

		writeErr := w.Err()
		status := summary.Status
		errMsg := summary.ErrorMessage
		if writeErr != nil {
			status = ScanStatusFailed
			if errMsg != "" {
				errMsg = errMsg + "; database error: " + writeErr.Error()
			} else {
				errMsg = "database error: " + writeErr.Error()
			}
		}
		if status != ScanStatusCompleted && status != ScanStatusCancelled && status != ScanStatusFailed {
			status = ScanStatusFailed
		}

		completedAt := summary.CompletedAt
		if completedAt.IsZero() {
			completedAt = time.Now()
		}
		durationMs := completedAt.Sub(w.startedAt).Milliseconds()
		if durationMs < 0 {
			durationMs = 0
		}

		var errMsgPtr any
		if errMsg != "" {
			errMsgPtr = errMsg
		}

		_, updateErr := w.store.writeDB.ExecContext(
			context.Background(),
			`UPDATE scans
			 SET status = ?, completed_at = ?, total_files = ?, total_dirs = ?,
			     total_bytes = ?, error_count = ?, duration_ms = ?, error_message = ?
			 WHERE id = ?`,
			status,
			formatTime(completedAt),
			summary.TotalFiles,
			summary.TotalDirs,
			summary.TotalBytes,
			summary.ErrorCount,
			durationMs,
			errMsgPtr,
			w.scanID,
		)

		w.finishErr = errors.Join(writeErr, updateErr)
	})
	return w.finishErr
}

func (w *ScanWriter) run() {
	defer close(w.doneCh)

	ctx := context.Background()
	openStack := make([]dirStackItem, 0, 16)
	pending := make([]EntryEvent, 0, w.batchSize)
	extStats := make(map[string]*statAcc)
	catStats := make(map[string]*statAcc)

	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		if err := w.flushBatch(ctx, pending, &openStack, extStats, catStats); err != nil {
			return err
		}
		pending = pending[:0]
		return nil
	}

	for ev := range w.eventsCh {
		pending = append(pending, ev)
		if len(pending) >= w.batchSize {
			if err := flush(); err != nil {
				w.setErr(err)
				return
			}
		}
	}

	if err := flush(); err != nil {
		w.setErr(err)
		return
	}

	if err := w.flushStats(ctx, extStats, catStats); err != nil {
		w.setErr(err)
	}
}

func (w *ScanWriter) flushBatch(
	ctx context.Context,
	batch []EntryEvent,
	openStack *[]dirStackItem,
	extStats map[string]*statAcc,
	catStats map[string]*statAcc,
) error {
	tx, err := w.store.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin batch tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	insertStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO entries (
			scan_id, parent_id, name, abs_path, rel_path,
			extension, entry_type, size_bytes, modified_at, mode, inspected
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare entry insert: %w", err)
	}
	defer func() {
		_ = insertStmt.Close()
	}()

	var dirUpdates []dirSizeUpdate
	nextStack := make([]dirStackItem, len(*openStack))
	copy(nextStack, *openStack)

	batchExt := make(map[string]*statAcc)
	batchCat := make(map[string]*statAcc)

	for _, ev := range batch {
		switch ev.Kind {
		case EntryEventOpenDir:
			var parentID any
			if len(nextStack) > 0 {
				parentID = nextStack[len(nextStack)-1].id
			}
			inspected := boolToInt(ev.Inspected)
			res, err := insertStmt.ExecContext(
				ctx,
				w.scanID,
				parentID,
				ev.Name,
				ev.AbsPath,
				ev.RelPath,
				"",
				EntryTypeDir,
				ev.SizeBytes,
				formatTime(ev.ModifiedAt),
				int64(ev.Mode),
				inspected,
			)
			if err != nil {
				return fmt.Errorf("insert directory %q: %w", ev.AbsPath, err)
			}
			id, err := res.LastInsertId()
			if err != nil {
				return fmt.Errorf("last insert id for dir %q: %w", ev.AbsPath, err)
			}
			nextStack = append(nextStack, dirStackItem{id: id, path: ev.AbsPath})

		case EntryEventCloseDir:
			if len(nextStack) == 0 {
				return fmt.Errorf("directory stack underflow closing %q", ev.AbsPath)
			}
			top := nextStack[len(nextStack)-1]
			nextStack = nextStack[:len(nextStack)-1]
			dirUpdates = append(dirUpdates, dirSizeUpdate{
				id:        top.id,
				sizeBytes: ev.SizeBytes,
				inspected: ev.Inspected,
			})

		case EntryEventUninspectedDir:
			var parentID any
			if len(nextStack) > 0 {
				parentID = nextStack[len(nextStack)-1].id
			}
			if _, err := insertStmt.ExecContext(
				ctx,
				w.scanID,
				parentID,
				ev.Name,
				ev.AbsPath,
				ev.RelPath,
				"",
				EntryTypeDir,
				0,
				formatTime(ev.ModifiedAt),
				int64(ev.Mode),
				0,
			); err != nil {
				return fmt.Errorf("insert uninspected dir %q: %w", ev.AbsPath, err)
			}

		case EntryEventFile:
			var parentID any
			if len(nextStack) > 0 {
				parentID = nextStack[len(nextStack)-1].id
			}
			ext := normalizeExtension(ev.Extension)
			inspected := boolToInt(ev.Inspected)
			size := ev.SizeBytes
			if size < 0 {
				size = 0
			}
			if _, err := insertStmt.ExecContext(
				ctx,
				w.scanID,
				parentID,
				ev.Name,
				ev.AbsPath,
				ev.RelPath,
				ext,
				EntryTypeFile,
				size,
				formatTime(ev.ModifiedAt),
				int64(ev.Mode),
				inspected,
			); err != nil {
				return fmt.Errorf("insert file %q: %w", ev.AbsPath, err)
			}
			if ev.Inspected {
				addStat(batchExt, ext, size)
				addStat(batchCat, CategorizeExtension(ext), size)
			}

		default:
			return fmt.Errorf("unknown entry event kind: %d", ev.Kind)
		}
	}

	if len(dirUpdates) > 0 {
		updateStmt, err := tx.PrepareContext(ctx, `UPDATE entries SET size_bytes = ?, inspected = ? WHERE id = ?`)
		if err != nil {
			return fmt.Errorf("prepare dir size update: %w", err)
		}
		defer func() {
			_ = updateStmt.Close()
		}()
		for _, u := range dirUpdates {
			if _, err := updateStmt.ExecContext(ctx, u.sizeBytes, boolToInt(u.inspected), u.id); err != nil {
				return fmt.Errorf("update dir id %d size: %w", u.id, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit batch tx: %w", err)
	}

	*openStack = nextStack
	mergeStats(extStats, batchExt)
	mergeStats(catStats, batchCat)
	return nil
}

func (w *ScanWriter) flushStats(ctx context.Context, extStats, catStats map[string]*statAcc) error {
	if len(extStats) == 0 && len(catStats) == 0 {
		return nil
	}

	tx, err := w.store.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin stats tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if len(extStats) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO extension_stats (scan_id, extension, file_count, total_bytes)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(scan_id, extension) DO UPDATE SET
				file_count = excluded.file_count,
				total_bytes = excluded.total_bytes`)
		if err != nil {
			return fmt.Errorf("prepare extension_stats insert: %w", err)
		}
		defer func() {
			_ = stmt.Close()
		}()
		for ext, acc := range extStats {
			if _, err := stmt.ExecContext(ctx, w.scanID, ext, acc.count, acc.bytes); err != nil {
				return fmt.Errorf("insert extension stat %q: %w", ext, err)
			}
		}
	}

	if len(catStats) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO category_stats (scan_id, category, file_count, total_bytes)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(scan_id, category) DO UPDATE SET
				file_count = excluded.file_count,
				total_bytes = excluded.total_bytes`)
		if err != nil {
			return fmt.Errorf("prepare category_stats insert: %w", err)
		}
		defer func() {
			_ = stmt.Close()
		}()
		for cat, acc := range catStats {
			if _, err := stmt.ExecContext(ctx, w.scanID, cat, acc.count, acc.bytes); err != nil {
				return fmt.Errorf("insert category stat %q: %w", cat, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit stats tx: %w", err)
	}
	return nil
}

func addStat(m map[string]*statAcc, key string, size int64) {
	acc, ok := m[key]
	if !ok {
		acc = &statAcc{}
		m[key] = acc
	}
	acc.count++
	acc.bytes += size
}

func mergeStats(dst, src map[string]*statAcc) {
	for k, s := range src {
		d, ok := dst[k]
		if !ok {
			d = &statAcc{}
			dst[k] = d
		}
		d.count += s.count
		d.bytes += s.bytes
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Compile-time check that sql.Tx is referenced cleanly for WithTx callers.
var _ = (*sql.Tx)(nil)
