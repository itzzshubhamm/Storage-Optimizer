//go:build windows

package platform

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	foDelete          = 0x0003
	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400
)

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

var (
	modShell32          = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOperation = modShell32.NewProc("SHFileOperationW")
)

// MoveToTrash moves path to the Windows Recycle Bin using SHFileOperationW (FOF_ALLOWUNDO).
// Moving to the Recycle Bin does not reclaim volume space until emptied, so
// RecoveredBytesKnown is intentionally false.
func MoveToTrash(path string) (TrashResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return TrashResult{}, err
	}
	clean := filepath.Clean(abs)
	utf16Path, err := windows.UTF16FromString(clean)
	if err != nil {
		return TrashResult{}, fmt.Errorf("%w: encode path: %v", ErrTrashUnavailable, err)
	}
	// SHFileOperationW requires a double-null-terminated string list.
	utf16Path = append(utf16Path, 0)

	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &utf16Path[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofNoErrorUI | fofSilent,
	}

	ret, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return TrashResult{}, fmt.Errorf("%w: SHFileOperationW failed with code %d", ErrTrashUnavailable, ret)
	}
	if op.fAnyOperationsAborted != 0 {
		return TrashResult{}, fmt.Errorf("%w: operation aborted", ErrTrashUnavailable)
	}

	return TrashResult{
		MovedToTrash:        true,
		RecoveredBytes:      0,
		RecoveredBytesKnown: false,
	}, nil
}
