//go:build windows

package platform

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	errNotFoundWin32        = syscall.Errno(1168) // ERROR_NOT_FOUND
	maxCredentialBlobBytes  = 2560
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

var (
	modAdvapi32     = windows.NewLazySystemDLL("advapi32.dll")
	procCredWriteW  = modAdvapi32.NewProc("CredWriteW")
	procCredReadW   = modAdvapi32.NewProc("CredReadW")
	procCredDeleteW = modAdvapi32.NewProc("CredDeleteW")
	procCredFree    = modAdvapi32.NewProc("CredFree")
)

func credTarget(service, key string) string {
	return service + "/" + key
}

// KeyringSet stores a secret in the Windows Credential Manager.
func KeyringSet(service, key string, secret []byte) error {
	if len(secret) > maxCredentialBlobBytes {
		return fmt.Errorf("credential blob exceeds Windows Credential Manager limit (%d bytes)", maxCredentialBlobBytes)
	}
	target, err := windows.UTF16PtrFromString(credTarget(service, key))
	if err != nil {
		return err
	}
	userPtr, err := windows.UTF16PtrFromString(key)
	if err != nil {
		return err
	}

	var blobPtr *byte
	if len(secret) > 0 {
		blobPtr = &secret[0]
	}

	cred := winCredential{
		Type:               credTypeGeneric,
		TargetName:         target,
		CredentialBlobSize: uint32(len(secret)),
		CredentialBlob:     blobPtr,
		Persist:            credPersistLocalMachine,
		UserName:           userPtr,
	}

	r1, _, callErr := procCredWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if r1 == 0 {
		return fmt.Errorf("CredWriteW failed: %w", callErr)
	}
	return nil
}

// KeyringGet retrieves a secret from the Windows Credential Manager.
// Returns (nil, ErrKeyringUnavailable) if no entry is found.
func KeyringGet(service, key string) ([]byte, error) {
	target, err := windows.UTF16PtrFromString(credTarget(service, key))
	if err != nil {
		return nil, err
	}

	var credPtr *winCredential
	r1, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(target)),
		credTypeGeneric,
		0,
		uintptr(unsafe.Pointer(&credPtr)),
	)
	if r1 == 0 {
		if errors.Is(callErr, errNotFoundWin32) {
			return nil, nil
		}
		return nil, fmt.Errorf("CredReadW failed: %w", callErr)
	}
	defer func() {
		_, _, _ = procCredFree.Call(uintptr(unsafe.Pointer(credPtr)))
	}()

	if credPtr.CredentialBlobSize == 0 || credPtr.CredentialBlob == nil {
		return []byte{}, nil
	}
	src := unsafe.Slice(credPtr.CredentialBlob, credPtr.CredentialBlobSize)
	out := make([]byte, len(src))
	copy(out, src)
	return out, nil
}

// KeyringDelete removes a secret from the Windows Credential Manager.
// Missing entries are ignored without error.
func KeyringDelete(service, key string) error {
	target, err := windows.UTF16PtrFromString(credTarget(service, key))
	if err != nil {
		return err
	}
	r1, _, callErr := procCredDeleteW.Call(
		uintptr(unsafe.Pointer(target)),
		credTypeGeneric,
		0,
	)
	if r1 == 0 && !errors.Is(callErr, errNotFoundWin32) {
		return fmt.Errorf("CredDeleteW failed: %w", callErr)
	}
	return nil
}
