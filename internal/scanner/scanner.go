package scanner

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Scanner traverses directories and aggregates storage metrics.
type Scanner struct {
	topN       int
	onProgress func(Progress)
}

// New creates a Scanner with the provided options.
func New(opts ScanOptions) *Scanner {
	topN := opts.TopN
	if topN <= 0 {
		topN = DefaultTopN
	}
	return &Scanner{
		topN:       topN,
		onProgress: opts.OnProgress,
	}
}

// Scan recursively scans root and returns aggregated storage metrics and top-N items.
func (s *Scanner) Scan(ctx context.Context, root string) (ScanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	startedAt := time.Now()
	cleanRoot, err := validateRootPath(root)
	if err != nil {
		return ScanResult{
			RootPath:    root,
			StartedAt:   startedAt,
			CompletedAt: time.Now(),
		}, err
	}

	result := ScanResult{
		RootPath:     cleanRoot,
		StartedAt:    startedAt,
		LargestFiles: make([]FileInfo, 0),
		LargestDirs:  make([]FileInfo, 0),
	}

	if ctx.Err() != nil {
		result.CompletedAt = time.Now()
		result.Canceled = true
		return result, ctx.Err()
	}

	w := newWalker(cleanRoot, s.topN, s.onProgress)
	walkErr := w.walk(ctx)

	w.finalize(&result)
	result.CompletedAt = time.Now()

	if walkErr != nil {
		if errors.Is(walkErr, context.Canceled) || errors.Is(walkErr, context.DeadlineExceeded) || ctx.Err() != nil {
			result.Canceled = true
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
		}
		return result, walkErr
	}

	return result, nil
}

func validateRootPath(root string) (string, error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidPath)
	}

	// Normalize bare Windows drive letters such as "C:" to "C:\".
	if len(trimmed) == 2 && trimmed[1] == ':' {
		trimmed += string(filepath.Separator)
	}

	cleanRoot := filepath.Clean(trimmed)
	info, err := os.Lstat(cleanRoot)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: root path is a symbolic link or reparse point", ErrInvalidPath)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: path is not a directory", ErrInvalidPath)
	}

	return cleanRoot, nil
}

// topNHeap is a min-heap ordered by FileInfo.Size ascending (and Path descending
// as tie-breaker so lexicographically smaller paths win ties).
type topNHeap struct {
	items []FileInfo
	limit int
}

func newTopNHeap(limit int) *topNHeap {
	capHint := limit
	if capHint < 0 {
		capHint = 0
	}
	return &topNHeap{
		items: make([]FileInfo, 0, capHint),
		limit: limit,
	}
}

func (h *topNHeap) Len() int { return len(h.items) }

func (h *topNHeap) Less(i, j int) bool {
	if h.items[i].Size != h.items[j].Size {
		return h.items[i].Size < h.items[j].Size
	}
	// Larger path is considered "smaller" in the min-heap so it gets evicted first on ties.
	return h.items[i].Path > h.items[j].Path
}

func (h *topNHeap) Swap(i, j int) { h.items[i], h.items[j] = h.items[j], h.items[i] }

func (h *topNHeap) Push(x any) {
	h.items = append(h.items, x.(FileInfo))
}

func (h *topNHeap) Pop() any {
	n := len(h.items)
	item := h.items[n-1]
	h.items = h.items[:n-1]
	return item
}

func (h *topNHeap) consider(item FileInfo) {
	if h.limit <= 0 {
		return
	}
	if len(h.items) < h.limit {
		heap.Push(h, item)
		return
	}
	minItem := h.items[0]
	if item.Size > minItem.Size || (item.Size == minItem.Size && item.Path < minItem.Path) {
		h.items[0] = item
		heap.Fix(h, 0)
	}
}

func (h *topNHeap) sortedDesc() []FileInfo {
	out := make([]FileInfo, len(h.items))
	copy(out, h.items)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return out[i].Path < out[j].Path
	})
	return out
}
