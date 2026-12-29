package duplicates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"storage-pilot/internal/platform"
	"storage-pilot/internal/store"
)

const (
	// HashAlgorithm identifies the cryptographic hash used for duplicate verification.
	HashAlgorithm = "sha256"

	// partialHashChunkBytes is the head and tail read size for Stage 2 partial hashing.
	partialHashChunkBytes = 64 * 1024

	// streamBufBytes bounds memory per hashing worker during full-file streaming SHA-256.
	streamBufBytes = 64 * 1024

	// DefaultProgressInterval throttles duplicate-scan progress IPC events.
	DefaultProgressInterval = 150 * time.Millisecond
)

// Progress reports live duplicate-detection progress.
type Progress struct {
	ScanID           int64  `json:"scanId"`
	RunID            int64  `json:"runId"`
	Stage            string `json:"stage"`
	CandidateSizes   int64  `json:"candidateSizes"`
	ProcessedSizes   int64  `json:"processedSizes"`
	HashedFiles      int64  `json:"hashedFiles"`
	DuplicateGroups  int64  `json:"duplicateGroups"`
	ReclaimableBytes int64  `json:"reclaimableBytes"`
	ErrorCount       int64  `json:"errorCount"`
}

// FindRequest configures a duplicate-detection run over an existing scan.
type FindRequest struct {
	ScanID  int64 `json:"scanId"`
	MinSize int64 `json:"minSize,omitempty"`
}

// FindResult summarizes a completed, cancelled, or failed duplicate-detection run.
type FindResult struct {
	RunID              int64  `json:"runId"`
	ScanID             int64  `json:"scanId"`
	Status             string `json:"status"`
	GroupCount         int64  `json:"groupCount"`
	DuplicateFileCount int64  `json:"duplicateFileCount"`
	TotalDupBytes      int64  `json:"totalDupBytes"`
	ReclaimableBytes   int64  `json:"reclaimableBytes"`
	ErrorCount         int64  `json:"errorCount"`
	Canceled           bool   `json:"canceled"`
}

// Finder executes staged, streaming, cancellation-aware duplicate detection.
type Finder struct {
	store      *store.Store
	workers    int
	onProgress func(Progress)
}

// New creates a Finder backed by st.
func New(st *store.Store, workers int, onProgress func(Progress)) *Finder {
	if workers <= 0 {
		w := runtime.GOMAXPROCS(0)
		if w < 2 {
			w = 2
		}
		if w > 4 {
			w = 4
		}
		workers = w
	}
	return &Finder{
		store:      st,
		workers:    workers,
		onProgress: onProgress,
	}
}

// Find runs the staged duplicate-detection pipeline:
// 1. Group candidate files by exact size (> 0, count >= 2) using SQLite pagination.
// 2. Compute/reuse partial SHA-256 (first 64 KiB + last 64 KiB).
// 3. Compute/reuse full streaming SHA-256 only for partial-hash collisions.
// 4. Re-check file metadata after hashing to reject files modified mid-hash.
// 5. Persist duplicate groups where full hash + size match, recommending one original to keep.
func (f *Finder) Find(ctx context.Context, req FindRequest) (FindResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.ScanID <= 0 {
		return FindResult{}, fmt.Errorf("%w: scanId must be positive", store.ErrInvalidQuery)
	}
	if err := ctx.Err(); err != nil {
		return FindResult{
			ScanID:   req.ScanID,
			Status:   store.ScanStatusCancelled,
			Canceled: true,
		}, nil
	}
	minSize := req.MinSize
	if minSize < 1 {
		minSize = 1
	}

	// Ensure scan exists.
	if _, err := f.store.GetScanSummary(ctx, req.ScanID); err != nil {
		return FindResult{}, err
	}

	startedAt := time.Now()
	runID, err := f.store.CreateDuplicateRun(ctx, req.ScanID, startedAt)
	if err != nil {
		return FindResult{}, err
	}

	result := FindResult{
		RunID:  runID,
		ScanID: req.ScanID,
		Status: store.ScanStatusCompleted,
	}

	var hashedFiles atomic.Int64
	var errorCount atomic.Int64
	var groupCount atomic.Int64
	var dupFileCount atomic.Int64
	var totalDupBytes atomic.Int64
	var reclaimableBytes atomic.Int64
	var processedSizes atomic.Int64
	var candidateSizes atomic.Int64

	var emitMu sync.Mutex
	var lastEmit time.Time
	emit := func(stage string, force bool) {
		if f.onProgress == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		now := time.Now()
		if !force && !lastEmit.IsZero() && now.Sub(lastEmit) < DefaultProgressInterval {
			return
		}
		lastEmit = now
		f.onProgress(Progress{
			ScanID:           req.ScanID,
			RunID:            runID,
			Stage:            stage,
			CandidateSizes:   candidateSizes.Load(),
			ProcessedSizes:   processedSizes.Load(),
			HashedFiles:      hashedFiles.Load(),
			DuplicateGroups:  groupCount.Load(),
			ReclaimableBytes: reclaimableBytes.Load(),
			ErrorCount:       errorCount.Load(),
		})
	}

	emit("grouping", true)

	const sizePage = 200
	offset := 0
	var runErr error

outer:
	for {
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		sizes, err := f.store.ListCandidateDuplicateSizes(ctx, req.ScanID, minSize, sizePage, offset)
		if err != nil {
			runErr = err
			break
		}
		if len(sizes) == 0 {
			break
		}
		candidateSizes.Add(int64(len(sizes)))
		offset += len(sizes)

		for _, sz := range sizes {
			if err := ctx.Err(); err != nil {
				runErr = err
				break outer
			}
			files, err := f.store.ListFilesBySize(ctx, req.ScanID, sz)
			if err != nil {
				errorCount.Add(1)
				continue
			}
			if len(files) < 2 {
				processedSizes.Add(1)
				continue
			}

			// Stage 2: Partial hash using bounded concurrency.
			emit("partial_hash", false)
			partialBuckets, errs := f.hashBatch(ctx, files, true, &hashedFiles)
			errorCount.Add(int64(errs))
			if err := ctx.Err(); err != nil {
				runErr = err
				break outer
			}

			// Stage 3: Full streaming hash only for partial-hash collisions.
			for _, bucket := range partialBuckets {
				if len(bucket) < 2 {
					continue
				}
				emit("full_hash", false)
				fullBuckets, errs := f.hashBatch(ctx, bucket, false, &hashedFiles)
				errorCount.Add(int64(errs))
				if err := ctx.Err(); err != nil {
					runErr = err
					break outer
				}

				for fullHash, group := range fullBuckets {
					if len(group) < 2 {
						continue
					}
					// Deterministically recommend keeping the oldest (tie-broken by path).
					sort.Slice(group, func(i, j int) bool {
						if !group[i].ModifiedAt.Equal(group[j].ModifiedAt) {
							return group[i].ModifiedAt.Before(group[j].ModifiedAt)
						}
						return group[i].AbsPath < group[j].AbsPath
					})

					members := make([]store.DuplicateGroupMember, len(group))
					for i, e := range group {
						members[i] = store.DuplicateGroupMember{
							EntryID:         e.ID,
							AbsPath:         e.AbsPath,
							Name:            e.Name,
							ModifiedAt:      e.ModifiedAt,
							KeepRecommended: i == 0,
						}
					}

					fileCount := int64(len(group))
					total := sz * fileCount
					// Never count the retained original as reclaimable space.
					reclaimable := sz * (fileCount - 1)

					if _, err := f.store.InsertDuplicateGroup(ctx, runID, store.DuplicateGroupInsert{
						FullHash:         fullHash,
						SizeBytes:        sz,
						FileCount:        fileCount,
						TotalBytes:       total,
						ReclaimableBytes: reclaimable,
						Members:          members,
					}); err != nil {
						errorCount.Add(1)
						continue
					}

					groupCount.Add(1)
					dupFileCount.Add(fileCount)
					totalDupBytes.Add(total)
					reclaimableBytes.Add(reclaimable)
				}
			}

			processedSizes.Add(1)
			emit("hashing", false)
		}
	}

	completedAt := time.Now()
	result.GroupCount = groupCount.Load()
	result.DuplicateFileCount = dupFileCount.Load()
	result.TotalDupBytes = totalDupBytes.Load()
	result.ReclaimableBytes = reclaimableBytes.Load()
	result.ErrorCount = errorCount.Load()

	var errMsg string
	if runErr != nil {
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			result.Status = store.ScanStatusCancelled
			result.Canceled = true
		} else {
			result.Status = store.ScanStatusFailed
			errMsg = runErr.Error()
		}
	}

	finishErr := f.store.FinishDuplicateRun(ctx, store.DuplicateRunRecord{
		ID:                 runID,
		ScanID:             req.ScanID,
		Status:             result.Status,
		CompletedAt:        &completedAt,
		GroupCount:         result.GroupCount,
		DuplicateFileCount: result.DuplicateFileCount,
		TotalDupBytes:      result.TotalDupBytes,
		ReclaimableBytes:   result.ReclaimableBytes,
		ErrorCount:         result.ErrorCount,
		ErrorMessage:       errMsg,
	})

	emit("done", true)

	if finishErr != nil {
		return result, fmt.Errorf("finalize duplicate run: %w", finishErr)
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		return result, runErr
	}
	return result, nil
}

func (f *Finder) hashBatch(ctx context.Context, files []store.EntryRecord, partial bool, hashedCount *atomic.Int64) (map[string][]store.EntryRecord, int) {
	type jobResult struct {
		entry store.EntryRecord
		hash  string
		ok    bool
		err   error
	}

	jobs := make(chan store.EntryRecord, len(files))
	for _, e := range files {
		jobs <- e
	}
	close(jobs)

	workerCount := f.workers
	if workerCount > len(files) {
		workerCount = len(files)
	}

	results := make(chan jobResult, len(files))
	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, streamBufBytes)
			for entry := range jobs {
				if ctx.Err() != nil {
					return
				}
				h, err := f.hashEntry(ctx, entry, partial, buf)
				if err != nil {
					results <- jobResult{entry: entry, err: err}
					continue
				}
				hashedCount.Add(1)
				results <- jobResult{entry: entry, hash: h, ok: true}
			}
		}()
	}

	wg.Wait()
	close(results)

	buckets := make(map[string][]store.EntryRecord)
	errCount := 0
	for res := range results {
		if res.err != nil {
			errCount++
			continue
		}
		if res.ok && res.hash != "" {
			buckets[res.hash] = append(buckets[res.hash], res.entry)
		}
	}
	return buckets, errCount
}

func (f *Finder) hashEntry(ctx context.Context, entry store.EntryRecord, partial bool, buf []byte) (string, error) {
	meta, err := platform.StatMeta(entry.AbsPath)
	if err != nil {
		return "", err
	}
	if meta.IsSymlink || meta.IsReparsePoint || meta.IsCloudOnly {
		return "", errors.New("skipping symlink, reparse point, or cloud-only file")
	}
	if meta.LogicalSize != entry.SizeBytes {
		return "", errors.New("file size changed since scan")
	}

	// Check reusable cache first.
	if cached, found, err := f.store.GetCachedFileHash(ctx, entry.AbsPath, meta.LogicalSize, meta.ModifiedAt, HashAlgorithm); err == nil && found {
		if partial && cached.PartialHash != "" {
			return cached.PartialHash, nil
		}
		if !partial && cached.FullHash != "" {
			return cached.FullHash, nil
		}
	}

	var digest string
	if partial {
		digest, err = computePartialSHA256(ctx, entry.AbsPath, meta.LogicalSize)
	} else {
		digest, err = computeFullSHA256(ctx, entry.AbsPath, buf)
	}
	if err != nil {
		return "", err
	}

	// TOCTOU race guard: re-verify size & modified time immediately after reading.
	after, err := platform.StatMeta(entry.AbsPath)
	if err != nil {
		return "", err
	}
	if after.LogicalSize != meta.LogicalSize || !after.ModifiedAt.Equal(meta.ModifiedAt) {
		return "", errors.New("file modified during hashing")
	}

	cacheRec := store.FileHashCache{
		EntryID:    entry.ID,
		AbsPath:    entry.AbsPath,
		SizeBytes:  meta.LogicalSize,
		ModifiedAt: meta.ModifiedAt,
		Algorithm:  HashAlgorithm,
	}
	if partial {
		cacheRec.PartialHash = digest
	} else {
		cacheRec.FullHash = digest
	}
	_ = f.store.UpsertFileHash(ctx, cacheRec)

	return digest, nil
}

func computePartialSHA256(ctx context.Context, path string, size int64) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if size <= 2*partialHashChunkBytes {
		if _, err := copyWithContext(ctx, h, f, make([]byte, minInt(int(size), streamBufBytes))); err != nil {
			return "", err
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	}

	head := make([]byte, partialHashChunkBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	h.Write(head[:n])

	if err := ctx.Err(); err != nil {
		return "", err
	}

	tail := make([]byte, partialHashChunkBytes)
	if _, err := f.Seek(size-partialHashChunkBytes, io.SeekStart); err != nil {
		return "", err
	}
	n, err = io.ReadFull(f, tail)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	h.Write(tail[:n])

	return hex.EncodeToString(h.Sum(nil)), nil
}

func computeFullSHA256(ctx context.Context, path string, buf []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := copyWithContext(ctx, h, f, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader, buf []byte) (int64, error) {
	if len(buf) == 0 {
		buf = make([]byte, streamBufBytes)
	}
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		nr, rErr := src.Read(buf)
		if nr > 0 {
			nw, wErr := dst.Write(buf[:nr])
			written += int64(nw)
			if wErr != nil {
				return written, wErr
			}
		}
		if rErr == io.EOF {
			return written, nil
		}
		if rErr != nil {
			return written, rErr
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
