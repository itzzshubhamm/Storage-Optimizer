package scanner

import (
	"errors"
	"time"
)

const (
	// DefaultTopN is the default maximum number of largest files and directories returned.
	DefaultTopN = 100

	// MaxRecordedErrors caps the number of sample error messages stored in a ScanResult.
	MaxRecordedErrors = 50
)

// ErrInvalidPath is returned when the requested scan root does not exist,
// is empty, or is not a directory.
var ErrInvalidPath = errors.New("invalid scan path")

// FileInfo describes metadata for a scanned file or directory.
type FileInfo struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Extension  string    `json:"extension"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modifiedAt"`
	IsDir      bool      `json:"isDir"`
}

// Progress reports incremental scan metrics while traversal is running.
type Progress struct {
	CurrentPath string `json:"currentPath"`
	TotalFiles  int64  `json:"totalFiles"`
	TotalDirs   int64  `json:"totalDirs"`
	TotalBytes  int64  `json:"totalBytes"`
	FailedPaths int64  `json:"failedPaths"`
}

// ScanOptions configures a filesystem scan.
type ScanOptions struct {
	TopN       int
	OnProgress func(Progress)
}

// ScanResult holds aggregated statistics and top-N findings from a scan.
type ScanResult struct {
	RootPath     string     `json:"rootPath"`
	StartedAt    time.Time  `json:"startedAt"`
	CompletedAt  time.Time  `json:"completedAt"`
	TotalFiles   int64      `json:"totalFiles"`
	TotalDirs    int64      `json:"totalDirs"`
	TotalBytes   int64      `json:"totalBytes"`
	LargestFiles []FileInfo `json:"largestFiles"`
	LargestDirs  []FileInfo `json:"largestDirs"`
	FailedPaths  int64      `json:"failedPaths"`
	Canceled     bool       `json:"canceled"`
	Errors       []string   `json:"errors,omitempty"`
}
