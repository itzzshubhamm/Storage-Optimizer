package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func openTestStore(t *testing.T, batchSize int) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(context.Background(), Options{
		Path:          dbPath,
		BatchSize:     batchSize,
		ChannelBuffer: 64,
		MaxReadConns:  4,
	})
	if err != nil {
		t.Fatalf("Open(%q): %v", dbPath, err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

func TestCategorizeExtension(t *testing.T) {
	cases := map[string]string{
		".JPG":   CategoryImages,
		"png":    CategoryImages,
		".mp4":   CategoryVideos,
		".mp3":   CategoryAudio,
		".pdf":   CategoryDocuments,
		".ZIP":   CategoryArchives,
		".go":    CategoryCode,
		".ts":    CategoryCode,
		".exe":   CategoryApplications,
		".dll":   CategorySystem,
		".xyz99": CategoryOther,
		"":       CategoryOther,
	}
	for ext, want := range cases {
		if got := CategorizeExtension(ext); got != want {
			t.Errorf("CategorizeExtension(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestStoreInitMigrationsReopenAndEmptyQueries(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "storagepilot.db")
	ctx := context.Background()

	st, err := Open(ctx, Options{Path: dbPath})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	var version int
	if err := st.readDB.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if version != 2 {
		t.Fatalf("schema version = %d, want 2", version)
	}

	hist, err := st.GetScanHistory(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetScanHistory on empty db: %v", err)
	}
	if len(hist.Items) != 0 || hist.Page.Total != 0 || hist.Page.HasMore {
		t.Fatalf("unexpected empty scan history: %+v", hist)
	}

	if _, err := st.GetScanSummary(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetScanSummary(999) err = %v, want ErrNotFound", err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Closing twice must be safe.
	if err := st.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := st.GetScanHistory(ctx, 10, 0); !errors.Is(err, ErrStoreClosed) {
		t.Fatalf("query after Close err = %v, want ErrStoreClosed", err)
	}

	// Reopening must be idempotent.
	st2, err := Open(ctx, Options{Path: dbPath})
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer func() { _ = st2.Close() }()

	if err := st2.readDB.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatalf("query schema_migrations after reopen: %v", err)
	}
	if version != 2 {
		t.Fatalf("reopened schema version = %d, want 2", version)
	}
}

func TestStoreMigrationV1ToV2PreservesData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v1.db")
	ctx := context.Background()

	// Manually create a v1 database with one scan and two entries.
	rawDB, err := sql.Open("sqlite", buildDSN(dbPath, false))
	if err != nil {
		t.Fatalf("open raw v1 db: %v", err)
	}
	if err := configureWriter(ctx, rawDB, false); err != nil {
		_ = rawDB.Close()
		t.Fatalf("configure v1 db: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
		CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)`); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if err := applyMigration(ctx, rawDB, migrations[0]); err != nil {
		_ = rawDB.Close()
		t.Fatalf("apply v1 migration: %v", err)
	}
	now := formatTime(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if _, err := rawDB.ExecContext(ctx,
		`INSERT INTO scans (id, runtime_scan_id, root_path, status, started_at, completed_at, total_files, total_dirs, total_bytes)
		 VALUES (1, 1, 'C:\legacy', 'completed', ?, ?, 1, 0, 512)`, now, now); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx,
		`INSERT INTO entries (id, scan_id, parent_id, name, abs_path, rel_path, extension, entry_type, size_bytes, modified_at, mode, inspected)
		 VALUES (1, 1, NULL, 'legacy', 'C:\legacy', '.', '', 'dir', 512, ?, 0, 1)`, now); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx,
		`INSERT INTO entries (id, scan_id, parent_id, name, abs_path, rel_path, extension, entry_type, size_bytes, modified_at, mode, inspected)
		 VALUES (2, 1, 1, 'old.txt', 'C:\legacy\old.txt', 'old.txt', '.txt', 'file', 512, ?, 0, 1)`, now); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	_ = rawDB.Close()

	// Reopening via Store.Open must upgrade to v2 while preserving all v1 rows intact.
	st, err := Open(ctx, Options{Path: dbPath})
	if err != nil {
		t.Fatalf("Open(upgrade v1->v2): %v", err)
	}
	defer func() { _ = st.Close() }()

	var ver int
	if err := st.readDB.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if ver != 2 {
		t.Fatalf("upgraded schema version = %d, want 2", ver)
	}
	files, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: 1})
	if err != nil || files.Page.Total != 1 || files.Items[0].Name != "old.txt" || files.Items[0].SizeBytes != 512 {
		t.Fatalf("v1 entry lost or corrupted after migration: %+v err=%v", files, err)
	}
	// New nullable columns default to NULL/empty rather than fabricated values.
	var alloc sql.NullInt64
	if err := st.readDB.QueryRowContext(ctx, `SELECT allocated_bytes FROM entries WHERE id = 2`).Scan(&alloc); err != nil {
		t.Fatal(err)
	}
	if alloc.Valid {
		t.Fatalf("expected NULL allocated_bytes on migrated v1 row, got %d", alloc.Int64)
	}
}

func TestStoreEmptyDirectories(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t, 10)
	now := time.Now().UTC()

	w, err := st.BeginScan(ctx, 1, `C:\root`, now)
	if err != nil {
		t.Fatal(err)
	}
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "root", AbsPath: `C:\root`, RelPath: ".", ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "empty_a", AbsPath: `C:\root\empty_a`, RelPath: "empty_a", ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "empty_a", AbsPath: `C:\root\empty_a`, RelPath: "empty_a", SizeBytes: 0, ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "parent_only", AbsPath: `C:\root\parent_only`, RelPath: "parent_only", ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "empty_leaf", AbsPath: `C:\root\parent_only\empty_leaf`, RelPath: "parent_only/empty_leaf", ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "empty_leaf", AbsPath: `C:\root\parent_only\empty_leaf`, RelPath: "parent_only/empty_leaf", SizeBytes: 0, ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "parent_only", AbsPath: `C:\root\parent_only`, RelPath: "parent_only", SizeBytes: 0, ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventUninspectedDir, Name: "locked", AbsPath: `C:\root\locked`, RelPath: "locked", ModifiedAt: now, Inspected: false})
	mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "root", AbsPath: `C:\root`, RelPath: ".", SizeBytes: 0, ModifiedAt: now, Inspected: true})
	if err := w.Finish(ScanFinish{Status: ScanStatusCompleted, CompletedAt: now, TotalDirs: 4}); err != nil {
		t.Fatal(err)
	}

	page, err := st.GetEmptyDirectories(ctx, w.ScanID(), 10, 0)
	if err != nil {
		t.Fatalf("GetEmptyDirectories: %v", err)
	}
	// Only empty_a and empty_leaf are true empty inspected dirs (parent_only has a child, locked is uninspected).
	if page.Page.Total != 2 || page.Items[0].Name != "empty_a" || page.Items[1].Name != "empty_leaf" {
		t.Fatalf("unexpected empty directories: %+v", page)
	}
}

func TestStoreForeignKeysAndTxRollback(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t, 10)

	// Attempting to insert an entry referencing a non-existent scan_id must fail due to FK enforcement.
	_, err := st.writeDB.ExecContext(ctx, `
		INSERT INTO entries (scan_id, parent_id, name, abs_path, rel_path, extension, entry_type, size_bytes, modified_at, mode, inspected)
		VALUES (99999, NULL, 'orphan', 'C:\orphan', '.', '', 'dir', 0, ?, 0, 1)`, formatTime(time.Now()))
	if err == nil {
		t.Fatal("expected foreign key error inserting orphan entry, got nil")
	}

	// WithTx rollback must leave no partial row behind.
	boom := errors.New("forced rollback")
	err = st.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scans (runtime_scan_id, root_path, status, started_at) VALUES (1, 'C:\tmp', 'running', ?)`,
			formatTime(time.Now()),
		); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithTx err = %v, want %v", err, boom)
	}

	hist, err := st.GetScanHistory(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetScanHistory: %v", err)
	}
	if hist.Page.Total != 0 {
		t.Fatalf("expected 0 scans after rollback, got %d", hist.Page.Total)
	}
}

func TestStoreDuplicatePathsAcrossSeparateScans(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t, 10)
	baseTime := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

	runOne := func(runtimeID uint64, fileSize int64) int64 {
		w, err := st.BeginScan(ctx, runtimeID, `C:\shared`, baseTime)
		if err != nil {
			t.Fatalf("BeginScan: %v", err)
		}
		mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "shared", AbsPath: `C:\shared`, RelPath: ".", ModifiedAt: baseTime, Inspected: true})
		mustEmit(t, w, EntryEvent{Kind: EntryEventFile, Name: "same.txt", AbsPath: `C:\shared\same.txt`, RelPath: "same.txt", Extension: ".txt", SizeBytes: fileSize, ModifiedAt: baseTime, Inspected: true})
		mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "shared", AbsPath: `C:\shared`, RelPath: ".", SizeBytes: fileSize, ModifiedAt: baseTime, Inspected: true})
		if err := w.Finish(ScanFinish{
			Status:      ScanStatusCompleted,
			CompletedAt: baseTime.Add(time.Second),
			TotalFiles:  1,
			TotalBytes:  fileSize,
		}); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		return w.ScanID()
	}

	id1 := runOne(1, 100)
	id2 := runOne(1, 250) // Same runtimeScanID and same path must still succeed with distinct DB IDs.
	if id1 == id2 {
		t.Fatalf("expected distinct permanent scan IDs, both = %d", id1)
	}

	s1, err := st.GetScanSummary(ctx, id1)
	if err != nil {
		t.Fatalf("GetScanSummary(id1): %v", err)
	}
	s2, err := st.GetScanSummary(ctx, id2)
	if err != nil {
		t.Fatalf("GetScanSummary(id2): %v", err)
	}
	if s1.Scan.TotalBytes != 100 || s2.Scan.TotalBytes != 250 {
		t.Fatalf("unexpected totals: s1=%d s2=%d", s1.Scan.TotalBytes, s2.Scan.TotalBytes)
	}
}

func TestStoreHierarchyStatsQueriesAndPagination(t *testing.T) {
	ctx := context.Background()
	// Small batch size forces multiple transactions including a partial final batch.
	st := openTestStore(t, 4)

	t1 := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	t4 := t3.Add(time.Hour)

	w, err := st.BeginScan(ctx, 7, `C:\root`, t1)
	if err != nil {
		t.Fatalf("BeginScan: %v", err)
	}
	scanID := w.ScanID()

	events := []EntryEvent{
		{Kind: EntryEventOpenDir, Name: "root", AbsPath: `C:\root`, RelPath: ".", ModifiedAt: t1, Inspected: true},
		{Kind: EntryEventFile, Name: "photo.jpg", AbsPath: `C:\root\photo.jpg`, RelPath: "photo.jpg", Extension: ".JPG", SizeBytes: 500, ModifiedAt: t1, Inspected: true},
		{Kind: EntryEventFile, Name: "notes_100%.md", AbsPath: `C:\root\notes_100%.md`, RelPath: "notes_100%.md", Extension: ".md", SizeBytes: 150, ModifiedAt: t2, Inspected: true},
		{Kind: EntryEventOpenDir, Name: "dev", AbsPath: `C:\root\dev`, RelPath: "dev", ModifiedAt: t2, Inspected: true},
		{Kind: EntryEventFile, Name: "main.go", AbsPath: `C:\root\dev\main.go`, RelPath: "dev/main.go", Extension: ".go", SizeBytes: 300, ModifiedAt: t3, Inspected: true},
		{Kind: EntryEventFile, Name: "mystery.qzx", AbsPath: `C:\root\dev\mystery.qzx`, RelPath: "dev/mystery.qzx", Extension: ".qzx", SizeBytes: 50, ModifiedAt: t2, Inspected: true},
		{Kind: EntryEventOpenDir, Name: "media", AbsPath: `C:\root\dev\media`, RelPath: "dev/media", ModifiedAt: t4, Inspected: true},
		{Kind: EntryEventFile, Name: "clip.mp4", AbsPath: `C:\root\dev\media\clip.mp4`, RelPath: "dev/media/clip.mp4", Extension: ".mp4", SizeBytes: 2000, ModifiedAt: t4, Inspected: true},
		{Kind: EntryEventCloseDir, Name: "media", AbsPath: `C:\root\dev\media`, RelPath: "dev/media", SizeBytes: 2000, ModifiedAt: t4, Inspected: true},
		{Kind: EntryEventCloseDir, Name: "dev", AbsPath: `C:\root\dev`, RelPath: "dev", SizeBytes: 2350, ModifiedAt: t2, Inspected: true},
		{Kind: EntryEventUninspectedDir, Name: "locked", AbsPath: `C:\root\locked`, RelPath: "locked", ModifiedAt: t1, Inspected: false},
		{Kind: EntryEventCloseDir, Name: "root", AbsPath: `C:\root`, RelPath: ".", SizeBytes: 3000, ModifiedAt: t1, Inspected: true},
	}
	for _, ev := range events {
		mustEmit(t, w, ev)
	}
	if err := w.Finish(ScanFinish{
		Status:      ScanStatusCompleted,
		CompletedAt: t1.Add(2 * time.Second),
		TotalFiles:  5,
		TotalDirs:   3,
		TotalBytes:  3000,
		ErrorCount:  1,
	}); err != nil {
		t.Fatalf("Finish: %v", err)
	}

	// Summary + category + extension stats.
	sum, err := st.GetScanSummary(ctx, scanID)
	if err != nil {
		t.Fatalf("GetScanSummary: %v", err)
	}
	if sum.Scan.Status != ScanStatusCompleted || sum.Scan.TotalBytes != 3000 || sum.Scan.TotalFiles != 5 {
		t.Fatalf("unexpected scan summary: %+v", sum.Scan)
	}
	if len(sum.CategoryStats) != 5 {
		t.Fatalf("got %d categories, want 5: %+v", len(sum.CategoryStats), sum.CategoryStats)
	}
	if sum.CategoryStats[0].Category != CategoryVideos || sum.CategoryStats[0].TotalBytes != 2000 {
		t.Errorf("top category = %+v, want Videos 2000", sum.CategoryStats[0])
	}
	if len(sum.ExtensionStats) != 5 {
		t.Fatalf("got %d extensions, want 5: %+v", len(sum.ExtensionStats), sum.ExtensionStats)
	}

	// Root directory children (dirs before files, paginated).
	rootPage, err := st.GetDirectoryChildren(ctx, DirectoryChildrenRequest{
		ScanID: scanID,
		Limit:  10,
		Offset: 0,
		SortBy: SortBySize,
	})
	if err != nil {
		t.Fatalf("GetDirectoryChildren(root): %v", err)
	}
	if rootPage.Parent == nil || rootPage.Parent.SizeBytes != 3000 {
		t.Fatalf("unexpected root parent: %+v", rootPage.Parent)
	}
	if len(rootPage.Directories) != 2 || len(rootPage.Files) != 2 {
		t.Fatalf("got %d dirs, %d files; want 2 and 2", len(rootPage.Directories), len(rootPage.Files))
	}
	if rootPage.Directories[0].Name != "dev" || rootPage.Directories[0].SizeBytes != 2350 {
		t.Errorf("top dir = %+v, want dev (2350)", rootPage.Directories[0])
	}
	if rootPage.Directories[1].Name != "locked" || rootPage.Directories[1].Inspected {
		t.Errorf("locked dir = %+v, want inspected=false", rootPage.Directories[1])
	}

	// Drill into dev directory.
	devID := rootPage.Directories[0].ID
	devPage, err := st.GetDirectoryChildren(ctx, DirectoryChildrenRequest{
		ScanID:   scanID,
		ParentID: &devID,
		Limit:    2,
		Offset:   0,
		SortBy:   SortByName,
	})
	if err != nil {
		t.Fatalf("GetDirectoryChildren(dev): %v", err)
	}
	if devPage.Page.Total != 3 || !devPage.Page.HasMore {
		t.Fatalf("unexpected dev pagination: %+v", devPage.Page)
	}

	// QueryFiles filters: min/max size, extension, category, Other, escaped LIKE, path scope, date range.
	minS, maxS := int64(100), int64(600)
	sizeRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, MinSize: &minS, MaxSize: &maxS, SortBy: SortBySize, SortOrder: SortAsc})
	if err != nil {
		t.Fatalf("QueryFiles(size): %v", err)
	}
	if sizeRes.Page.Total != 3 || sizeRes.Items[0].Name != "notes_100%.md" {
		t.Fatalf("unexpected size filter result: %+v", sizeRes)
	}

	extRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, Extension: "GO"})
	if err != nil || extRes.Page.Total != 1 || extRes.Items[0].Name != "main.go" {
		t.Fatalf("QueryFiles(ext): %+v err=%v", extRes, err)
	}

	catRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, Category: CategoryImages})
	if err != nil || catRes.Page.Total != 1 || catRes.Items[0].Name != "photo.jpg" {
		t.Fatalf("QueryFiles(category=Images): %+v err=%v", catRes, err)
	}

	otherRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, Category: CategoryOther})
	if err != nil || otherRes.Page.Total != 1 || otherRes.Items[0].Name != "mystery.qzx" {
		t.Fatalf("QueryFiles(category=Other): %+v err=%v", otherRes, err)
	}

	likeRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, NameContains: "100%"})
	if err != nil || likeRes.Page.Total != 1 || likeRes.Items[0].Name != "notes_100%.md" {
		t.Fatalf("QueryFiles(NameContains=100%%): %+v err=%v", likeRes, err)
	}

	scopeRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, PathPrefix: "dev"})
	if err != nil || scopeRes.Page.Total != 3 {
		t.Fatalf("QueryFiles(PathPrefix=dev): %+v err=%v", scopeRes, err)
	}

	modAfter := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	dateRes, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, ModifiedAfter: &modAfter, SortBy: SortByModified, SortOrder: SortDesc})
	if err != nil || dateRes.Page.Total != 2 || dateRes.Items[0].Name != "clip.mp4" {
		t.Fatalf("QueryFiles(ModifiedAfter): %+v err=%v", dateRes, err)
	}

	// Whitelist rejects SQL injection attempts.
	if _, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, SortBy: "size_bytes; DROP TABLE entries"}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("expected ErrInvalidQuery for invalid sortBy, got %v", err)
	}
	if _, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, SortOrder: "sideways"}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("expected ErrInvalidQuery for invalid sortOrder, got %v", err)
	}

	// GetLargestFiles from SQLite.
	top2, err := st.GetLargestFiles(ctx, scanID, 2)
	if err != nil {
		t.Fatalf("GetLargestFiles: %v", err)
	}
	if len(top2) != 2 || top2[0].Name != "clip.mp4" || top2[1].Name != "photo.jpg" {
		t.Fatalf("unexpected GetLargestFiles result: %+v", top2)
	}
}

func TestStorePartialStatusesNoLostFinalBatchAndConcurrentReads(t *testing.T) {
	ctx := context.Background()
	// Batch size 10 with 27 files forces 2 full batches + 1 final partial batch of 7 files.
	st := openTestStore(t, 10)
	now := time.Now().UTC()

	// Test cancelled scan preserves all already-emitted entries and final batch.
	w, err := st.BeginScan(ctx, 1, `C:\big`, now)
	if err != nil {
		t.Fatalf("BeginScan: %v", err)
	}
	scanID := w.ScanID()
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "big", AbsPath: `C:\big`, RelPath: ".", ModifiedAt: now, Inspected: true})

	// Run concurrent reads while the writer is actively flushing batches.
	var readerWG sync.WaitGroup
	readErrCh := make(chan error, 1)
	stopReads := make(chan struct{})
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		for {
			select {
			case <-stopReads:
				return
			default:
				if _, err := st.GetScanHistory(ctx, 10, 0); err != nil {
					select {
					case readErrCh <- err:
					default:
					}
					return
				}
				runtime.Gosched()
			}
		}
	}()

	const totalFiles = 27
	for i := 0; i < totalFiles; i++ {
		name := fmt.Sprintf("file_%02d.txt", i)
		mustEmit(t, w, EntryEvent{
			Kind:       EntryEventFile,
			Name:       name,
			AbsPath:    filepath.Join(`C:\big`, name),
			RelPath:    name,
			Extension:  ".txt",
			SizeBytes:  10,
			ModifiedAt: now,
			Inspected:  true,
		})
	}
	mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "big", AbsPath: `C:\big`, RelPath: ".", SizeBytes: totalFiles * 10, ModifiedAt: now, Inspected: true})

	if err := w.Finish(ScanFinish{
		Status:      ScanStatusCancelled,
		CompletedAt: now.Add(time.Second),
		TotalFiles:  totalFiles,
		TotalBytes:  totalFiles * 10,
	}); err != nil {
		t.Fatalf("Finish(cancelled): %v", err)
	}
	close(stopReads)
	readerWG.Wait()

	select {
	case err := <-readErrCh:
		t.Fatalf("concurrent reader failed during active scan: %v", err)
	default:
	}

	sum, err := st.GetScanSummary(ctx, scanID)
	if err != nil {
		t.Fatalf("GetScanSummary: %v", err)
	}
	if sum.Scan.Status != ScanStatusCancelled {
		t.Fatalf("status = %q, want %q", sum.Scan.Status, ScanStatusCancelled)
	}
	files, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, Limit: 100})
	if err != nil {
		t.Fatalf("QueryFiles: %v", err)
	}
	if files.Page.Total != totalFiles {
		t.Fatalf("persisted files = %d, want %d (final batch lost?)", files.Page.Total, totalFiles)
	}

	// Test failed scan retains partial inventory and is marked failed.
	w2, err := st.BeginScan(ctx, 2, `C:\fail`, now)
	if err != nil {
		t.Fatalf("BeginScan(fail): %v", err)
	}
	mustEmit(t, w2, EntryEvent{Kind: EntryEventOpenDir, Name: "fail", AbsPath: `C:\fail`, RelPath: ".", ModifiedAt: now, Inspected: true})
	mustEmit(t, w2, EntryEvent{Kind: EntryEventFile, Name: "partial.bin", AbsPath: `C:\fail\partial.bin`, RelPath: "partial.bin", Extension: ".bin", SizeBytes: 77, ModifiedAt: now, Inspected: true})
	mustEmit(t, w2, EntryEvent{Kind: EntryEventCloseDir, Name: "fail", AbsPath: `C:\fail`, RelPath: ".", SizeBytes: 77, ModifiedAt: now, Inspected: true})
	if err := w2.Finish(ScanFinish{
		Status:       ScanStatusFailed,
		CompletedAt:  now.Add(time.Second),
		TotalFiles:   1,
		TotalBytes:   77,
		ErrorCount:   1,
		ErrorMessage: "simulated failure",
	}); err != nil {
		t.Fatalf("Finish(failed): %v", err)
	}
	sum2, err := st.GetScanSummary(ctx, w2.ScanID())
	if err != nil {
		t.Fatalf("GetScanSummary(failed): %v", err)
	}
	if sum2.Scan.Status != ScanStatusFailed || sum2.Scan.ErrorMessage == "" {
		t.Fatalf("unexpected failed summary: %+v", sum2.Scan)
	}
	files2, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: w2.ScanID(), Limit: 10})
	if err != nil || files2.Page.Total != 1 {
		t.Fatalf("expected 1 partial file on failed scan, got %+v err=%v", files2, err)
	}
}

func TestStoreWriterFailureMarksScanFailed(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t, 2)
	now := time.Now().UTC()

	w, err := st.BeginScan(ctx, 1, `C:\dup`, now)
	if err != nil {
		t.Fatalf("BeginScan: %v", err)
	}
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "dup", AbsPath: `C:\dup`, RelPath: ".", ModifiedAt: now, Inspected: true})
	// Duplicate abs_path inside the same scan violates UNIQUE(scan_id, abs_path).
	mustEmit(t, w, EntryEvent{Kind: EntryEventFile, Name: "a.txt", AbsPath: `C:\dup\a.txt`, RelPath: "a.txt", Extension: ".txt", SizeBytes: 10, ModifiedAt: now, Inspected: true})
	_ = w.Emit(EntryEvent{Kind: EntryEventFile, Name: "a.txt", AbsPath: `C:\dup\a.txt`, RelPath: "a.txt", Extension: ".txt", SizeBytes: 10, ModifiedAt: now, Inspected: true})

	// Attempting to Finish with Completed status must be overridden to Failed.
	finishErr := w.Finish(ScanFinish{
		Status:      ScanStatusCompleted,
		CompletedAt: now.Add(time.Second),
		TotalFiles:  2,
		TotalBytes:  20,
	})
	if finishErr == nil {
		t.Fatal("expected Finish to return writer error, got nil")
	}

	sum, err := st.GetScanSummary(ctx, w.ScanID())
	if err != nil {
		t.Fatalf("GetScanSummary: %v", err)
	}
	if sum.Scan.Status != ScanStatusFailed {
		t.Fatalf("status = %q, want %q after DB error", sum.Scan.Status, ScanStatusFailed)
	}
}

func TestStoreWriterGoroutineTermination(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t, 50)
	now := time.Now().UTC()

	before := runtime.NumGoroutine()
	w, err := st.BeginScan(ctx, 1, `C:\g`, now)
	if err != nil {
		t.Fatalf("BeginScan: %v", err)
	}
	mustEmit(t, w, EntryEvent{Kind: EntryEventOpenDir, Name: "g", AbsPath: `C:\g`, RelPath: ".", ModifiedAt: now, Inspected: true})
	mustEmit(t, w, EntryEvent{Kind: EntryEventCloseDir, Name: "g", AbsPath: `C:\g`, RelPath: ".", SizeBytes: 0, ModifiedAt: now, Inspected: true})
	if err := w.Finish(ScanFinish{Status: ScanStatusCompleted, CompletedAt: now}); err != nil {
		t.Fatalf("Finish: %v", err)
	}

	after := runtime.NumGoroutine()
	if after > before+1 {
		t.Errorf("possible goroutine leak: before=%d after=%d", before, after)
	}
}

func mustEmit(t *testing.T, w *ScanWriter, ev EntryEvent) {
	t.Helper()
	if err := w.Emit(ev); err != nil {
		t.Fatalf("Emit(%+v): %v", ev, err)
	}
}
