//go:build darwin

package platform

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// ListDrives enumerates mounted macOS volumes without blocking on stalled network mounts.
func ListDrives() ([]DriveInfo, error) {
	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("getfsstat count: %w", err)
	}
	if count <= 0 {
		return []DriveInfo{}, nil
	}

	stats := make([]unix.Statfs_t, count)
	n, err := unix.Getfsstat(stats, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("getfsstat: %w", err)
	}

	drives := make([]DriveInfo, 0, n)
	for i := 0; i < n; i++ {
		st := stats[i]
		mount := unix.ByteSliceToString(st.Mntonname[:])
		fsType := unix.ByteSliceToString(st.Fstypename[:])
		if skipDarwinMount(mount, fsType) {
			continue
		}

		bsize := uint64(st.Bsize)
		total := st.Blocks * bsize
		free := st.Bfree * bsize
		avail := st.Bavail * bsize

		driveType := classifyDarwinDriveType(mount, fsType, st.Flags)
		name := mount
		if mount == "/" {
			name = "Macintosh HD (/)"
		} else if base := filepath.Base(mount); base != "" && base != "." {
			name = fmt.Sprintf("%s (%s)", base, mount)
		}

		drives = append(drives, DriveInfo{
			Name:               name,
			VolumeName:         filepath.Base(mount),
			MountPoint:         mount,
			FileSystem:         fsType,
			DriveType:          driveType,
			TotalBytes:         total,
			FreeBytes:          free,
			FreeBytesAvailable: avail,
			UsedBytes:          ComputeUsedBytes(total, free),
			Accessible:         true,
			ReadOnly:           st.Flags&unix.MNT_RDONLY != 0,
		})
	}
	return drives, nil
}

func skipDarwinMount(mount, fsType string) bool {
	if mount == "" {
		return true
	}
	switch fsType {
	case "devfs", "autofs", "nullfs", "fdesc", "volfs":
		return true
	}
	if strings.HasPrefix(mount, "/dev") || strings.HasPrefix(mount, "/System/Volumes/") {
		// Avoid surfacing internal APFS sealed system sub-volumes separately.
		if mount != "/System/Volumes/Data" {
			return true
		}
	}
	return false
}

func classifyDarwinDriveType(mount, fsType string, flags uint32) DriveType {
	switch fsType {
	case "smbfs", "nfs", "afpfs", "webdav", "fusefs_sshfs":
		return DriveRemote
	case "cd9660", "udf":
		return DriveOptical
	}
	if strings.HasPrefix(mount, "/Volumes/") {
		return DriveRemovable
	}
	if flags&unix.MNT_LOCAL != 0 {
		return DriveFixed
	}
	return DriveUnknown
}
