package platform

import (
	"errors"
	"time"
)

// DriveType classifies a logical drive or mounted volume.
type DriveType string

const (
	DriveFixed     DriveType = "fixed"
	DriveRemovable DriveType = "removable"
	DriveRemote    DriveType = "remote"
	DriveOptical   DriveType = "optical"
	DriveRAMDisk   DriveType = "ramdisk"
	DriveUnknown   DriveType = "unknown"
)

// ErrKeyringUnavailable is returned when no OS secure credential backend is available.
var ErrKeyringUnavailable = errors.New("secure credential storage is unavailable")

// ErrTrashUnavailable is returned when moving a path to OS Trash/Recycle Bin is not supported or fails.
var ErrTrashUnavailable = errors.New("trash operation unavailable")

// DriveInfo describes a logical drive or mounted volume across Windows, macOS, and Linux.
type DriveInfo struct {
	Name               string    `json:"name"`
	VolumeName         string    `json:"volumeName,omitempty"`
	MountPoint         string    `json:"mountPoint"`
	FileSystem         string    `json:"fileSystem,omitempty"`
	DriveType          DriveType `json:"driveType"`
	TotalBytes         uint64    `json:"totalBytes"`
	FreeBytes          uint64    `json:"freeBytes"`
	FreeBytesAvailable uint64    `json:"freeBytesAvailable"`
	UsedBytes          uint64    `json:"usedBytes"`
	Accessible         bool      `json:"accessible"`
	ReadOnly           bool      `json:"readOnly"`
}

// FileMeta captures platform-specific filesystem metadata beyond os.FileInfo.
// Unknown values are explicitly flagged rather than fabricated.
type FileMeta struct {
	LogicalSize    int64
	AllocatedBytes int64
	AllocatedKnown bool
	FileID         string
	FileIDKnown    bool
	IsSymlink      bool
	IsReparsePoint bool
	IsCloudOnly    bool
	IsHardLink     bool
	LinkCount      uint64
	ModifiedAt     time.Time
}

// TrashResult reports the outcome of a move-to-trash operation.
// Moving a file to Trash/Recycle Bin does not free disk space until Trash is emptied,
// so RecoveredBytesKnown is false unless confirmed removal occurred.
type TrashResult struct {
	MovedToTrash        bool
	RecoveredBytes      int64
	RecoveredBytesKnown bool
}

// ComputeUsedBytes safely returns total - free without unsigned underflow.
func ComputeUsedBytes(totalBytes, freeBytes uint64) uint64 {
	if totalBytes < freeBytes {
		return 0
	}
	return totalBytes - freeBytes
}

// DriveProbeTimeout caps per-volume probing so disconnected network shares
// cannot block drive enumeration indefinitely.
const DriveProbeTimeout = 2 * time.Second
