package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func seedBenchmarkDB(b *testing.B, numDirs, filesPerDir int) (*Store, int64) {
	b.Helper()
	dbPath := filepath.Join(b.TempDir(), "bench.db")
	st, err := Open(context.Background(), Options{
		Path:          dbPath,
		BatchSize:     DefaultBatchSize,
		ChannelBuffer: DefaultChannelBuffer,
	})
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })

	exts := []string{".go", ".ts", ".jpg", ".mp4", ".pdf", ".zip", ".log", ".bin", ".unknown"}
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	w, err := st.BeginScan(context.Background(), 1, `C:\bench`, now)
	if err != nil {
		b.Fatalf("BeginScan: %v", err)
	}
	if err := w.Emit(EntryEvent{Kind: EntryEventOpenDir, Name: "bench", AbsPath: `C:\bench`, RelPath: ".", ModifiedAt: now, Inspected: true}); err != nil {
		b.Fatal(err)
	}

	var totalBytes int64
	var totalFiles int64
	for d := 0; d < numDirs; d++ {
		dirName := fmt.Sprintf("dir_%03d", d)
		dirAbs := filepath.Join(`C:\bench`, dirName)
		if err := w.Emit(EntryEvent{Kind: EntryEventOpenDir, Name: dirName, AbsPath: dirAbs, RelPath: dirName, ModifiedAt: now, Inspected: true}); err != nil {
			b.Fatal(err)
		}
		var dirBytes int64
		for f := 0; f < filesPerDir; f++ {
			ext := exts[(d+f)%len(exts)]
			fname := fmt.Sprintf("file_%04d%s", f, ext)
			size := int64((f+1)*1024 + d*17)
			if err := w.Emit(EntryEvent{
				Kind:       EntryEventFile,
				Name:       fname,
				AbsPath:    filepath.Join(dirAbs, fname),
				RelPath:    dirName + "/" + fname,
				Extension:  ext,
				SizeBytes:  size,
				ModifiedAt: now.Add(-time.Duration(f) * time.Minute),
				Inspected:  true,
			}); err != nil {
				b.Fatal(err)
			}
			dirBytes += size
			totalBytes += size
			totalFiles++
		}
		if err := w.Emit(EntryEvent{Kind: EntryEventCloseDir, Name: dirName, AbsPath: dirAbs, RelPath: dirName, SizeBytes: dirBytes, ModifiedAt: now, Inspected: true}); err != nil {
			b.Fatal(err)
		}
	}
	if err := w.Emit(EntryEvent{Kind: EntryEventCloseDir, Name: "bench", AbsPath: `C:\bench`, RelPath: ".", SizeBytes: totalBytes, ModifiedAt: now, Inspected: true}); err != nil {
		b.Fatal(err)
	}
	if err := w.Finish(ScanFinish{
		Status:      ScanStatusCompleted,
		CompletedAt: now.Add(time.Second),
		TotalFiles:  totalFiles,
		TotalDirs:   int64(numDirs),
		TotalBytes:  totalBytes,
	}); err != nil {
		b.Fatal(err)
	}
	return st, w.ScanID()
}

func BenchmarkBatchInsert10kFiles(b *testing.B) {
	ctx := context.Background()
	exts := []string{".go", ".ts", ".jpg", ".mp4", ".pdf", ".zip", ".log"}
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < b.N; i++ {
		b.StopTimer()
		st, err := Open(ctx, Options{
			Path:          filepath.Join(b.TempDir(), "insert.db"),
			BatchSize:     DefaultBatchSize,
			ChannelBuffer: DefaultChannelBuffer,
		})
		if err != nil {
			b.Fatalf("Open: %v", err)
		}
		b.StartTimer()

		w, err := st.BeginScan(ctx, 1, `C:\bench`, now)
		if err != nil {
			b.Fatalf("BeginScan: %v", err)
		}
		_ = w.Emit(EntryEvent{Kind: EntryEventOpenDir, Name: "bench", AbsPath: `C:\bench`, RelPath: ".", ModifiedAt: now, Inspected: true})
		const count = 10_000
		var totalBytes int64
		for f := 0; f < count; f++ {
			ext := exts[f%len(exts)]
			name := fmt.Sprintf("f_%05d%s", f, ext)
			size := int64(f * 512)
			totalBytes += size
			if err := w.Emit(EntryEvent{
				Kind:       EntryEventFile,
				Name:       name,
				AbsPath:    filepath.Join(`C:\bench`, name),
				RelPath:    name,
				Extension:  ext,
				SizeBytes:  size,
				ModifiedAt: now,
				Inspected:  true,
			}); err != nil {
				b.Fatalf("Emit: %v", err)
			}
		}
		_ = w.Emit(EntryEvent{Kind: EntryEventCloseDir, Name: "bench", AbsPath: `C:\bench`, RelPath: ".", SizeBytes: totalBytes, ModifiedAt: now, Inspected: true})
		if err := w.Finish(ScanFinish{
			Status:      ScanStatusCompleted,
			CompletedAt: now.Add(time.Second),
			TotalFiles:  count,
			TotalBytes:  totalBytes,
		}); err != nil {
			b.Fatalf("Finish: %v", err)
		}

		b.StopTimer()
		_ = st.Close()
	}
}

func BenchmarkQueriesOn10kFiles(b *testing.B) {
	st, scanID := seedBenchmarkDB(b, 50, 200) // 10,000 files, 50 dirs
	ctx := context.Background()

	b.Run("GetLargestFiles100", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := st.GetLargestFiles(ctx, scanID, 100); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("GetDirectoryChildrenRoot", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := st.GetDirectoryChildren(ctx, DirectoryChildrenRequest{ScanID: scanID, Limit: 50, SortBy: SortBySize}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("QueryFilesByCategory", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := st.QueryFiles(ctx, FileQueryRequest{ScanID: scanID, Category: CategoryVideos, SortBy: SortBySize, Limit: 50}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("GetScanSummary", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := st.GetScanSummary(ctx, scanID); err != nil {
				b.Fatal(err)
			}
		}
	})
}
