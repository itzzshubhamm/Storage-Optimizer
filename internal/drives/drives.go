package drives

import "storage-pilot/internal/platform"

// DriveInfo describes a logical drive or mounted volume and its storage capacity.
type DriveInfo struct {
	Name               string `json:"name"`
	VolumeName         string `json:"volumeName,omitempty"`
	MountPoint         string `json:"mountPoint"`
	FileSystem         string `json:"fileSystem,omitempty"`
	DriveType          string `json:"driveType"`
	TotalBytes         uint64 `json:"totalBytes"`
	FreeBytes          uint64 `json:"freeBytes"`
	FreeBytesAvailable uint64 `json:"freeBytesAvailable"`
	UsedBytes          uint64 `json:"usedBytes"`
	Accessible         bool   `json:"accessible"`
	ReadOnly           bool   `json:"readOnly"`
}

// List returns logical drives and mounted volumes across Windows, macOS, and Linux.
func List() ([]DriveInfo, error) {
	items, err := platform.ListDrives()
	if err != nil {
		return nil, err
	}
	out := make([]DriveInfo, 0, len(items))
	for _, d := range items {
		out = append(out, DriveInfo{
			Name:               d.Name,
			VolumeName:         d.VolumeName,
			MountPoint:         d.MountPoint,
			FileSystem:         d.FileSystem,
			DriveType:          string(d.DriveType),
			TotalBytes:         d.TotalBytes,
			FreeBytes:          d.FreeBytes,
			FreeBytesAvailable: d.FreeBytesAvailable,
			UsedBytes:          d.UsedBytes,
			Accessible:         d.Accessible,
			ReadOnly:           d.ReadOnly,
		})
	}
	return out, nil
}

func computeUsedBytes(totalBytes, freeBytes uint64) uint64 {
	return platform.ComputeUsedBytes(totalBytes, freeBytes)
}
