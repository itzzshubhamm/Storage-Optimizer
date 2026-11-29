package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

const progressEmitInterval = 100

type dirFrame struct {
	path    string
	name    string
	modTime time.Time
	size    int64
	isRoot  bool
}

type walker struct {
	root         string
	stack        []dirFrame
	largestFiles *topNHeap
	largestDirs  *topNHeap
	totalFiles   int64
	totalDirs    int64
	totalBytes   int64
	failedPaths  int64
	errors       []string
	onProgress   func(Progress)
	visitedCount int64
}

func newWalker(root string, topN int, onProgress func(Progress)) *walker {
	return &walker{
		root:         root,
		stack:        make([]dirFrame, 0, 16),
		largestFiles: newTopNHeap(topN),
		largestDirs:  newTopNHeap(topN),
		onProgress:   onProgress,
	}
}

func (w *walker) walk(ctx context.Context) error {
	err := filepath.WalkDir(w.root, func(path string, d fs.DirEntry, walkErr error) error {
		return w.visit(ctx, path, d, walkErr)
	})

	// Flush all open directory frames so nested directory sizes propagate upward.
	for len(w.stack) > 0 {
		w.popFrame()
	}

	if w.onProgress != nil {
		w.emitProgress(w.root)
	}

	return err
}

func (w *walker) visit(ctx context.Context, path string, d fs.DirEntry, walkErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if walkErr != nil {
		// filepath.WalkDir invokes the callback a second time for a directory
		// when os.ReadDir fails; that directory is already on top of the stack.
		if d != nil && len(w.stack) > 0 && w.stack[len(w.stack)-1].path == path {
			w.recordError(path, walkErr)
			return fs.SkipDir
		}
		w.unwindToParent(path)
		w.recordError(path, walkErr)
		if d != nil && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}

	if path != w.root {
		w.unwindToParent(path)
	}

	entryType := d.Type()

	// Never follow symbolic links, Windows junctions, or irregular reparse points.
	if entryType&fs.ModeSymlink != 0 {
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	if d.IsDir() && entryType&fs.ModeIrregular != 0 {
		return fs.SkipDir
	}

	if d.IsDir() {
		return w.handleDir(path, d)
	}

	// Skip non-regular special entries such as sockets, pipes, and devices.
	if entryType&(fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket|fs.ModeCharDevice) != 0 {
		return nil
	}

	w.handleFile(path, d)
	w.maybeEmitProgress(path)
	return nil
}

func (w *walker) handleDir(path string, d fs.DirEntry) error {
	var modTime time.Time
	if info, err := d.Info(); err == nil {
		modTime = info.ModTime()
	} else {
		w.recordError(path, err)
		if path != w.root {
			return fs.SkipDir
		}
	}

	isRoot := path == w.root
	w.stack = append(w.stack, dirFrame{
		path:    path,
		name:    d.Name(),
		modTime: modTime,
		isRoot:  isRoot,
	})
	if !isRoot {
		w.totalDirs++
	}
	w.maybeEmitProgress(path)
	return nil
}

func (w *walker) handleFile(path string, d fs.DirEntry) {
	info, err := d.Info()
	if err != nil {
		w.recordError(path, err)
		return
	}

	size := info.Size()
	if size < 0 {
		size = 0
	}

	w.totalFiles++
	w.totalBytes += size
	if len(w.stack) > 0 {
		w.stack[len(w.stack)-1].size += size
	}

	name := d.Name()
	w.largestFiles.consider(FileInfo{
		Name:       name,
		Path:       path,
		Extension:  strings.ToLower(filepath.Ext(name)),
		Size:       size,
		ModifiedAt: info.ModTime(),
		IsDir:      false,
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
}

func (w *walker) recordError(path string, err error) {
	w.failedPaths++
	if len(w.errors) < MaxRecordedErrors {
		w.errors = append(w.errors, fmt.Sprintf("%s: %v", path, err))
	}
}

func (w *walker) maybeEmitProgress(currentPath string) {
	if w.onProgress == nil {
		return
	}
	w.visitedCount++
	if w.visitedCount%progressEmitInterval == 0 {
		w.emitProgress(currentPath)
	}
}

func (w *walker) emitProgress(currentPath string) {
	w.onProgress(Progress{
		CurrentPath: currentPath,
		TotalFiles:  w.totalFiles,
		TotalDirs:   w.totalDirs,
		TotalBytes:  w.totalBytes,
		FailedPaths: w.failedPaths,
	})
}

func (w *walker) finalize(res *ScanResult) {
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
