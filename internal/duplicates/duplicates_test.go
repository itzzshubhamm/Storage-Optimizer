package duplicates

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"storage-pilot/internal/scanner"
	"storage-pilot/internal/store"
)

func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func scanIntoStore(t *testing.T, root string) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(context.Background(), store.Options{
		Path:      filepath.Join(t.TempDir(), "dup.db"),
		BatchSize: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	started := time.Now()
	w, err := st.BeginScan(context.Background(), 1, root, started)
	if err != nil {
		t.Fatal(err)
	}
	res, err := scanner.New(scanner.ScanOptions{
		ScanID: 1,
		Sink:   sinkAdapter{w: w},
	}).Scan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(store.ScanFinish{
		Status:      store.ScanStatusCompleted,
		CompletedAt: time.Now(),
		TotalFiles:  res.TotalFiles,
		TotalDirs:   res.TotalDirs,
		TotalBytes:  res.TotalBytes,
	}); err != nil {
		t.Fatal(err)
	}
	return st, w.ScanID()
}

type sinkAdapter struct{ w *store.ScanWriter }

func (s sinkAdapter) Emit(ev scanner.EntryEvent) error {
	var k store.EntryEventKind
	switch ev.Kind {
	case scanner.EntryOpenDir:
		k = store.EntryEventOpenDir
	case scanner.EntryCloseDir:
		k = store.EntryEventCloseDir
	case scanner.EntryFile:
		k = store.EntryEventFile
	case scanner.EntryUninspectedDir:
		k = store.EntryEventUninspectedDir
	}
	return s.w.Emit(store.EntryEvent{
		Kind:       k,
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

func TestFindDuplicatesGroupsReclaimableAndEdgeCases(t *testing.T) {
	root := t.TempDir()

	// Group 1: 3 identical files (100 bytes each => reclaimable = 200).
	dupA := bytes.Repeat([]byte("A"), 100)
	writeBytes(t, filepath.Join(root, "a1.bin"), dupA)
	writeBytes(t, filepath.Join(root, "sub", "a2.bin"), dupA)
	writeBytes(t, filepath.Join(root, "sub", "a3.bin"), dupA)

	// Same size (100 bytes), different content — must NOT be grouped.
	writeBytes(t, filepath.Join(root, "diff_same_size.bin"), bytes.Repeat([]byte("B"), 100))

	// Unique size — ignored.
	writeBytes(t, filepath.Join(root, "unique.bin"), bytes.Repeat([]byte("U"), 42))

	// Empty files — ignored.
	writeBytes(t, filepath.Join(root, "empty1.txt"), nil)
	writeBytes(t, filepath.Join(root, "empty2.txt"), nil)

	// Group 2: Large files (> 128 KiB) with identical head+tail but DIFFERENT middle!
	largeHead := bytes.Repeat([]byte("H"), 70*1024)
	largeTail := bytes.Repeat([]byte("T"), 70*1024)
	mid1 := bytes.Repeat([]byte("1"), 10*1024)
	mid2 := bytes.Repeat([]byte("2"), 10*1024)
	large1 := append(append(append([]byte{}, largeHead...), mid1...), largeTail...)
	large2 := append(append(append([]byte{}, largeHead...), mid2...), largeTail...)
	writeBytes(t, filepath.Join(root, "large_m1.dat"), large1)
	writeBytes(t, filepath.Join(root, "large_m2.dat"), large2)
	writeBytes(t, filepath.Join(root, "large_dup1.dat"), large1)

	// File deleted after scan before hashing — must not abort run.
	vanished := filepath.Join(root, "vanished1.bin")
	writeBytes(t, vanished, bytes.Repeat([]byte("V"), 80))
	writeBytes(t, filepath.Join(root, "vanished2.bin"), bytes.Repeat([]byte("V"), 80))

	// File modified after scan — must not be grouped with unmodified sibling.
	modFile := filepath.Join(root, "changed1.bin")
	writeBytes(t, modFile, bytes.Repeat([]byte("M"), 60))
	writeBytes(t, filepath.Join(root, "changed2.bin"), bytes.Repeat([]byte("M"), 60))

	st, scanID := scanIntoStore(t, root)

	// Delete & modify after scan completes.
	_ = os.Remove(vanished)
	writeBytes(t, modFile, bytes.Repeat([]byte("X"), 65))

	var progressEvents int
	finder := New(st, 2, func(p Progress) {
		progressEvents++
	})
	res, err := finder.Find(context.Background(), FindRequest{ScanID: scanID})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if res.Status != store.ScanStatusCompleted {
		t.Fatalf("status = %q, want completed", res.Status)
	}
	// Group 1 (dupA x3) + Group 2 (large1 x2). large_m2 differs in the middle so NOT a dup!
	if res.GroupCount != 2 {
		t.Fatalf("GroupCount = %d, want 2", res.GroupCount)
	}
	wantReclaim := int64(2*100 + len(large1))
	if res.ReclaimableBytes != wantReclaim {
		t.Fatalf("ReclaimableBytes = %d, want %d", res.ReclaimableBytes, wantReclaim)
	}
	if progressEvents == 0 {
		t.Error("expected progress events")
	}

	page, err := st.GetDuplicateGroups(context.Background(), scanID, res.RunID, 10, 0)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("GetDuplicateGroups: %+v err=%v", page, err)
	}
	// Largest reclaimable group first (large1).
	details, err := st.GetDuplicateGroupDetails(context.Background(), page.Items[0].ID)
	if err != nil {
		t.Fatalf("GetDuplicateGroupDetails: %v", err)
	}
	keepCount := 0
	for _, m := range details.Members {
		if m.KeepRecommended {
			keepCount++
		}
	}
	if keepCount != 1 {
		t.Errorf("expected exactly 1 keepRecommended member, got %d", keepCount)
	}

	// Second run should succeed reusing cached hashes.
	res2, err := finder.Find(context.Background(), FindRequest{ScanID: scanID})
	if err != nil || res2.GroupCount != 2 || res2.ReclaimableBytes != wantReclaim {
		t.Fatalf("cached second run failed: %+v err=%v", res2, err)
	}
}

func TestFindDuplicatesCancellation(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("Z"), 1024)
	writeBytes(t, filepath.Join(root, "z1.bin"), data)
	writeBytes(t, filepath.Join(root, "z2.bin"), data)
	st, scanID := scanIntoStore(t, root)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := New(st, 2, nil).Find(ctx, FindRequest{ScanID: scanID})
	if err != nil {
		t.Fatalf("expected nil error on canceled run, got %v", err)
	}
	if !res.Canceled || res.Status != store.ScanStatusCancelled {
		t.Fatalf("expected canceled run, got %+v", res)
	}
}
