//go:build windows

package platform

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// Windows file attribute flags for cloud placeholders / offline recall.
	fileAttrRecallOnOpen       = 0x00040000
	fileAttrRecallOnDataAccess = 0x00400000
	fileAttrOffline            = windows.FILE_ATTRIBUTE_OFFLINE
)

var (
	modKernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procGetCompressedFileSizeW = modKernel32.NewProc("GetCompressedFileSizeW")
)

// StatMeta collects Windows-specific file identity, hard-link count, allocated size,
// and reparse/cloud placeholder attributes without following symlinks.
func StatMeta(path string) (FileMeta, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return FileMeta{}, err
	}

	meta := FileMeta{
		LogicalSize: info.Size(),
		IsSymlink:   info.Mode()&os.ModeSymlink != 0,
		ModifiedAt:  info.ModTime(),
	}

	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return meta, nil
	}

	attrs, attrErr := windows.GetFileAttributes(ptr)
	if attrErr == nil {
		meta.IsReparsePoint = attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
		meta.IsCloudOnly = attrs&(fileAttrOffline|fileAttrRecallOnOpen|fileAttrRecallOnDataAccess) != 0
	}

	// Only probe allocated size and file ID for regular non-symlink, non-cloud files.
	if !meta.IsSymlink && !info.IsDir() && !meta.IsCloudOnly {
		if alloc, ok := getCompressedFileSize(ptr); ok {
			meta.AllocatedBytes = alloc
			meta.AllocatedKnown = true
		}

		// Open with FILE_READ_ATTRIBUTES (0) so metadata does not trigger content reads.
		h, openErr := windows.CreateFile(
			ptr,
			0,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
			0,
		)
		if openErr == nil {
			var bh windows.ByHandleFileInformation
			if idErr := windows.GetFileInformationByHandle(h, &bh); idErr == nil {
				id := (uint64(bh.FileIndexHigh) << 32) | uint64(bh.FileIndexLow)
				meta.FileID = fmt.Sprintf("%08x-%016x", bh.VolumeSerialNumber, id)
				meta.FileIDKnown = true
				meta.LinkCount = uint64(bh.NumberOfLinks)
				meta.IsHardLink = bh.NumberOfLinks > 1
			}
			_ = windows.CloseHandle(h)
		}
	}

	return meta, nil
}

func getCompressedFileSize(pathPtr *uint16) (int64, bool) {
	var high uint32
	low, _, errNo := procGetCompressedFileSizeW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&high)),
	)
	const invalidFileSize = 0xFFFFFFFF
	if uint32(low) == invalidFileSize && errNo != syscall.Errno(0) {
		return 0, false
	}
	return int64((uint64(high) << 32) | uint64(uint32(low))), true
}
