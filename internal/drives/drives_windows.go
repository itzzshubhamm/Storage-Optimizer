//go:build windows

package drives

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
)

func listDrives() ([]DriveInfo, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, fmt.Errorf("get logical drives: %w", err)
	}

	drives := make([]DriveInfo, 0, 8)
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}

		letter := rune('A' + i)
		mountPoint := fmt.Sprintf("%c:\\", letter)

		info, ok := inspectDrive(letter, mountPoint)
		if !ok {
			continue
		}
		drives = append(drives, info)
	}

	return drives, nil
}

func inspectDrive(letter rune, mountPoint string) (DriveInfo, bool) {
	rootPtr, err := windows.UTF16PtrFromString(mountPoint)
	if err != nil {
		return DriveInfo{}, false
	}

	driveType := windows.GetDriveType(rootPtr)
	if driveType == windows.DRIVE_UNKNOWN || driveType == windows.DRIVE_NO_ROOT_DIR {
		return DriveInfo{}, false
	}

	// Skip drives that are unready, disconnected, or inaccessible (e.g. empty optical
	// drives or offline network shares) so one unavailable drive does not fail discovery.
	var freeAvail, totalBytes, totalFreeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFreeBytes); err != nil {
		return DriveInfo{}, false
	}

	volumeName := readVolumeName(rootPtr)
	name := formatDriveName(volumeName, letter, driveType)

	return DriveInfo{
		Name:       name,
		MountPoint: mountPoint,
		TotalBytes: totalBytes,
		FreeBytes:  totalFreeBytes,
		UsedBytes:  computeUsedBytes(totalBytes, totalFreeBytes),
	}, true
}

func readVolumeName(rootPtr *uint16) string {
	buf := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumeInformation(rootPtr, &buf[0], uint32(len(buf)), nil, nil, nil, nil, 0); err != nil {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

func formatDriveName(volumeName string, letter rune, driveType uint32) string {
	if volumeName != "" {
		return fmt.Sprintf("%s (%c:)", volumeName, letter)
	}
	return fmt.Sprintf("%s (%c:)", driveTypeLabel(driveType), letter)
}

func driveTypeLabel(driveType uint32) string {
	switch driveType {
	case windows.DRIVE_FIXED:
		return "Local Disk"
	case windows.DRIVE_REMOVABLE:
		return "Removable Disk"
	case windows.DRIVE_REMOTE:
		return "Network Drive"
	case windows.DRIVE_CDROM:
		return "CD-ROM"
	case windows.DRIVE_RAMDISK:
		return "RAM Disk"
	default:
		return "Drive"
	}
}
