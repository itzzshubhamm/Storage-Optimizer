//go:build windows

package platform

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// ListDrives enumerates all logical Windows drives concurrently with a per-drive
// timeout so offline network shares cannot stall discovery indefinitely.
func ListDrives() ([]DriveInfo, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, fmt.Errorf("get logical drives: %w", err)
	}

	type indexed struct {
		idx  int
		info DriveInfo
		ok   bool
	}

	var letters []struct {
		idx    int
		letter rune
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) != 0 {
			letters = append(letters, struct {
				idx    int
				letter rune
			}{idx: i, letter: rune('A' + i)})
		}
	}

	results := make([]indexed, len(letters))
	var wg sync.WaitGroup
	for pos, item := range letters {
		wg.Add(1)
		go func(pos, idx int, letter rune) {
			defer wg.Done()
			info, ok := inspectDriveWithTimeout(letter, DriveProbeTimeout)
			results[pos] = indexed{idx: idx, info: info, ok: ok}
		}(pos, item.idx, item.letter)
	}
	wg.Wait()

	drives := make([]DriveInfo, 0, len(results))
	for _, r := range results {
		if r.ok {
			drives = append(drives, r.info)
		}
	}
	return drives, nil
}

func inspectDriveWithTimeout(letter rune, timeout time.Duration) (DriveInfo, bool) {
	mountPoint := fmt.Sprintf("%c:\\", letter)
	ch := make(chan struct {
		info DriveInfo
		ok   bool
	}, 1)

	go func() {
		info, ok := inspectDrive(letter, mountPoint)
		ch <- struct {
			info DriveInfo
			ok   bool
		}{info: info, ok: ok}
	}()

	select {
	case res := <-ch:
		return res.info, res.ok
	case <-time.After(timeout):
		return DriveInfo{
			Name:       fmt.Sprintf("Drive (%c:)", letter),
			MountPoint: mountPoint,
			DriveType:  DriveUnknown,
			Accessible: false,
		}, true
	}
}

func inspectDrive(letter rune, mountPoint string) (DriveInfo, bool) {
	rootPtr, err := windows.UTF16PtrFromString(mountPoint)
	if err != nil {
		return DriveInfo{}, false
	}

	rawType := windows.GetDriveType(rootPtr)
	if rawType == windows.DRIVE_UNKNOWN || rawType == windows.DRIVE_NO_ROOT_DIR {
		return DriveInfo{}, false
	}
	driveType := mapWindowsDriveType(rawType)

	var freeAvail, totalBytes, totalFreeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFreeBytes); err != nil {
		// Surface inaccessible/unready volumes explicitly rather than hanging or fabricating capacity.
		return DriveInfo{
			Name:       fmt.Sprintf("%s (%c:)", driveTypeDisplayName(driveType), letter),
			MountPoint: mountPoint,
			DriveType:  driveType,
			Accessible: false,
		}, true
	}

	volName, fsName, flags := readVolumeInfo(rootPtr)
	name := formatWindowsDriveName(volName, letter, driveType)
	readOnly := flags&windows.FILE_READ_ONLY_VOLUME != 0

	return DriveInfo{
		Name:               name,
		VolumeName:         volName,
		MountPoint:         mountPoint,
		FileSystem:         fsName,
		DriveType:          driveType,
		TotalBytes:         totalBytes,
		FreeBytes:          totalFreeBytes,
		FreeBytesAvailable: freeAvail,
		UsedBytes:          ComputeUsedBytes(totalBytes, totalFreeBytes),
		Accessible:         true,
		ReadOnly:           readOnly,
	}, true
}

func readVolumeInfo(rootPtr *uint16) (volumeName, fsName string, flags uint32) {
	volBuf := make([]uint16, windows.MAX_PATH+1)
	fsBuf := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumeInformation(
		rootPtr,
		&volBuf[0],
		uint32(len(volBuf)),
		nil,
		nil,
		&flags,
		&fsBuf[0],
		uint32(len(fsBuf)),
	); err != nil {
		return "", "", 0
	}
	return strings.TrimSpace(windows.UTF16ToString(volBuf)),
		strings.TrimSpace(windows.UTF16ToString(fsBuf)),
		flags
}

func formatWindowsDriveName(volumeName string, letter rune, driveType DriveType) string {
	if volumeName != "" {
		return fmt.Sprintf("%s (%c:)", volumeName, letter)
	}
	return fmt.Sprintf("%s (%c:)", driveTypeDisplayName(driveType), letter)
}

func mapWindowsDriveType(t uint32) DriveType {
	switch t {
	case windows.DRIVE_FIXED:
		return DriveFixed
	case windows.DRIVE_REMOVABLE:
		return DriveRemovable
	case windows.DRIVE_REMOTE:
		return DriveRemote
	case windows.DRIVE_CDROM:
		return DriveOptical
	case windows.DRIVE_RAMDISK:
		return DriveRAMDisk
	default:
		return DriveUnknown
	}
}

func driveTypeDisplayName(dt DriveType) string {
	switch dt {
	case DriveFixed:
		return "Local Disk"
	case DriveRemovable:
		return "Removable Disk"
	case DriveRemote:
		return "Network Drive"
	case DriveOptical:
		return "CD-ROM"
	case DriveRAMDisk:
		return "RAM Disk"
	default:
		return "Drive"
	}
}
