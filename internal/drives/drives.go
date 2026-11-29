package drives

// DriveInfo describes a logical Windows drive and its storage capacity.
type DriveInfo struct {
	Name       string `json:"name"`
	MountPoint string `json:"mountPoint"`
	TotalBytes uint64 `json:"totalBytes"`
	FreeBytes  uint64 `json:"freeBytes"`
	UsedBytes  uint64 `json:"usedBytes"`
}

// List returns all accessible logical drives on the host system.
func List() ([]DriveInfo, error) {
	return listDrives()
}

func computeUsedBytes(totalBytes, freeBytes uint64) uint64 {
	if totalBytes < freeBytes {
		return 0
	}
	return totalBytes - freeBytes
}
