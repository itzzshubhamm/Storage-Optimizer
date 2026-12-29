package store

import (
	"errors"
	"time"
)

const (
	// DefaultBatchSize is the default number of buffered index operations per SQLite write transaction.
	DefaultBatchSize = 750

	// DefaultChannelBuffer bounds memory usage between the scanner and the DB writer.
	DefaultChannelBuffer = 2048

	// DefaultPageSize is used when callers do not specify a pagination limit.
	DefaultPageSize = 100

	// MaxPageSize caps individual paginated IPC responses.
	MaxPageSize = 1000

	// timeLayout stores UTC timestamps in fixed-width ISO-8601 format so SQLite
	// lexicographical sorting and range comparisons are exact.
	timeLayout = "2006-01-02T15:04:05.000000000Z"
)

// Scan status values stored in scans.status.
const (
	ScanStatusRunning   = "running"
	ScanStatusCompleted = "completed"
	ScanStatusCancelled = "cancelled"
	ScanStatusFailed    = "failed"
)

// Entry type values stored in entries.entry_type.
const (
	EntryTypeFile = "file"
	EntryTypeDir  = "dir"
)

// Sort fields and directions for whitelisted query ordering.
const (
	SortByName     = "name"
	SortBySize     = "size"
	SortByModified = "modified"

	SortAsc  = "asc"
	SortDesc = "desc"
)

var (
	// ErrNotFound is returned when a requested scan or entry does not exist.
	ErrNotFound = errors.New("record not found")

	// ErrInvalidQuery is returned for malformed filter, sort, or pagination parameters.
	ErrInvalidQuery = errors.New("invalid query parameter")

	// ErrStoreClosed is returned when operations are attempted on a closed store.
	ErrStoreClosed = errors.New("store is closed")
)

// ScanRecord describes a persisted scan row in the scans table.
type ScanRecord struct {
	ID            int64      `json:"id"`
	RuntimeScanID uint64     `json:"runtimeScanId"`
	RootPath      string     `json:"rootPath"`
	Status        string     `json:"status"`
	StartedAt     time.Time  `json:"startedAt"`
	CompletedAt   *time.Time `json:"completedAt,omitempty"`
	TotalFiles    int64      `json:"totalFiles"`
	TotalDirs     int64      `json:"totalDirs"`
	TotalBytes    int64      `json:"totalBytes"`
	ErrorCount    int64      `json:"errorCount"`
	DurationMs    *int64     `json:"durationMs,omitempty"`
	ErrorMessage  string     `json:"errorMessage,omitempty"`
}

// EntryRecord describes a persisted file or directory row in the entries table.
type EntryRecord struct {
	ID             int64     `json:"id"`
	ScanID         int64     `json:"scanId"`
	ParentID       *int64    `json:"parentId,omitempty"`
	Name           string    `json:"name"`
	AbsPath        string    `json:"absPath"`
	RelPath        string    `json:"relPath"`
	Extension      string    `json:"extension"`
	EntryType      string    `json:"entryType"`
	SizeBytes      int64     `json:"sizeBytes"`
	AllocatedBytes *int64    `json:"allocatedBytes,omitempty"`
	FileID         string    `json:"fileId,omitempty"`
	ModifiedAt     time.Time `json:"modifiedAt"`
	Mode           uint32    `json:"mode"`
	Inspected      bool      `json:"inspected"`
}

// ExtensionStat holds per-scan aggregate counts and bytes for a file extension.
type ExtensionStat struct {
	Extension  string `json:"extension"`
	FileCount  int64  `json:"fileCount"`
	TotalBytes int64  `json:"totalBytes"`
}

// CategoryStat holds per-scan aggregate counts and bytes for a category.
type CategoryStat struct {
	Category   string `json:"category"`
	FileCount  int64  `json:"fileCount"`
	TotalBytes int64  `json:"totalBytes"`
}

// ScanSummary combines a scan row with its category and extension statistics.
type ScanSummary struct {
	Scan           ScanRecord      `json:"scan"`
	CategoryStats  []CategoryStat  `json:"categoryStats"`
	ExtensionStats []ExtensionStat `json:"extensionStats"`
}

// PageInfo describes pagination metadata returned by list queries.
type PageInfo struct {
	Limit   int   `json:"limit"`
	Offset  int   `json:"offset"`
	Total   int64 `json:"total"`
	HasMore bool  `json:"hasMore"`
}

// ScanHistoryPage contains a paginated slice of scans ordered newest first.
type ScanHistoryPage struct {
	Items []ScanRecord `json:"items"`
	Page  PageInfo     `json:"page"`
}

// DirectoryChildrenRequest specifies a paginated directory drill-down query.
type DirectoryChildrenRequest struct {
	ScanID    int64  `json:"scanId"`
	ParentID  *int64 `json:"parentId,omitempty"`
	Limit     int    `json:"limit"`
	Offset    int    `json:"offset"`
	SortBy    string `json:"sortBy,omitempty"`
	SortOrder string `json:"sortOrder,omitempty"`
}

// DirectoryChildrenPage contains child directories, child files, and pagination info.
type DirectoryChildrenPage struct {
	Parent      *EntryRecord  `json:"parent,omitempty"`
	Directories []EntryRecord `json:"directories"`
	Files       []EntryRecord `json:"files"`
	Page        PageInfo      `json:"page"`
}

// FileQueryRequest specifies filters, sorting, and pagination for QueryFiles.
type FileQueryRequest struct {
	ScanID         int64      `json:"scanId"`
	MinSize        *int64     `json:"minSize,omitempty"`
	MaxSize        *int64     `json:"maxSize,omitempty"`
	Extension      string     `json:"extension,omitempty"`
	Category       string     `json:"category,omitempty"`
	NameContains   string     `json:"nameContains,omitempty"`
	PathPrefix     string     `json:"pathPrefix,omitempty"`
	ModifiedAfter  *time.Time `json:"modifiedAfter,omitempty"`
	ModifiedBefore *time.Time `json:"modifiedBefore,omitempty"`
	SortBy         string     `json:"sortBy,omitempty"`
	SortOrder      string     `json:"sortOrder,omitempty"`
	Limit          int        `json:"limit"`
	Offset         int        `json:"offset"`
}

// FileQueryPage contains paginated file query results.
type FileQueryPage struct {
	Items []EntryRecord `json:"items"`
	Page  PageInfo      `json:"page"`
}

// FormatTime formats a timestamp in fixed-width UTC ISO-8601 format.
func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(timeLayout, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

func normalizePagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}
