package scanner

import (
	"errors"
	"time"
)

const (
	// DefaultTopN is the default maximum number of largest files and directories returned.
	DefaultTopN = 100

	// DefaultProgressInterval is the default time interval between progress updates.
	DefaultProgressInterval = 150 * time.Millisecond

	// MaxRecordedErrors caps the number of sample error messages stored in a ScanResult.
	MaxRecordedErrors = 50
)

// ErrInvalidPath is returned when the requested scan root does not exist,
// is empty, is a symlink/irregular entry, or is not a directory.
var ErrInvalidPath = errors.New("invalid scan path")

// ErrInaccessiblePath is returned when the scan root exists but cannot be opened or read.
var ErrInaccessiblePath = errors.New("inaccessible scan path")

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
	ScanID      uint64 `json:"scanId"`
	CurrentPath string `json:"currentPath"`
	TotalFiles  int64  `json:"totalFiles"`
	TotalDirs   int64  `json:"totalDirs"`
	TotalBytes  int64  `json:"totalBytes"`
	FailedPaths int64  `json:"failedPaths"`
}

// EntryEventKind identifies a streaming entry event emitted during traversal.
type EntryEventKind uint8

const (
	// EntryOpenDir marks entry into a directory frame.
	EntryOpenDir EntryEventKind = iota + 1
	// EntryCloseDir marks exit from a directory frame with its aggregated size.
	EntryCloseDir
	// EntryFile reports a discovered file entry (inspected or uninspected).
	EntryFile
	// EntryUninspectedDir reports a directory entry that could not be inspected or entered.
	EntryUninspectedDir
)

// EntryEvent carries metadata for one streamed file or directory entry.
type EntryEvent struct {
	Kind       EntryEventKind
	Name       string
	Path       string
	RelPath    string
	Extension  string
	Size       int64
	ModifiedAt time.Time
	Mode       uint32
	Inspected  bool
}

// EntrySink receives streamed filesystem events during a scan.
type EntrySink interface {
	Emit(ev EntryEvent) error
}

// ScanOptions configures a filesystem scan.
type ScanOptions struct {
	ScanID           uint64
	TopN             int
	ProgressInterval time.Duration
	OnProgress       func(Progress)
	Sink             EntrySink
}

// ScanResult holds aggregated statistics and top-N findings from a scan.
type ScanResult struct {
	ScanID          uint64     `json:"scanId"`
	PersistedScanID int64      `json:"persistedScanId,omitempty"`
	RootPath        string     `json:"rootPath"`
	StartedAt       time.Time  `json:"startedAt"`
	CompletedAt     time.Time  `json:"completedAt"`
	TotalFiles      int64      `json:"totalFiles"`
	TotalDirs       int64      `json:"totalDirs"`
	TotalBytes      int64      `json:"totalBytes"`
	LargestFiles    []FileInfo `json:"largestFiles"`
	LargestDirs     []FileInfo `json:"largestDirs"`
	FailedPaths     int64      `json:"failedPaths"`
	Canceled        bool       `json:"canceled"`
	Errors          []string   `json:"errors,omitempty"`
}
