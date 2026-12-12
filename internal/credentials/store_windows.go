//go:build windows

package credentials

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric                       = 1
	credPersistLocalMachine               = 2
	errorNotFound           syscall.Errno = 1168
)

type credential struct {
	Flags          uint32
	Type           uint32
	TargetName     *uint16
	Comment        *uint16
	LastWritten    windows.Filetime
	BlobSize       uint32
	Blob           *byte
	Persist        uint32
	AttributeCount uint32
	Attributes     uintptr
	TargetAlias    *uint16
	UserName       *uint16
}

var advapi32 = windows.NewLazySystemDLL("advapi32.dll")
var procCredWrite = advapi32.NewProc("CredWriteW")
var procCredRead = advapi32.NewProc("CredReadW")
var procCredDelete = advapi32.NewProc("CredDeleteW")
var procCredFree = advapi32.NewProc("CredFree")

type platformStore struct{}

func target(name string) string { return service + "/" + name }
func (platformStore) Set(name, value string) error {
	targetName, _ := windows.UTF16PtrFromString(target(name))
	user, _ := windows.UTF16PtrFromString(service)
	blob := []byte(value)
	item := credential{Type: credTypeGeneric, TargetName: targetName, Persist: credPersistLocalMachine, UserName: user, BlobSize: uint32(len(blob))}
	if len(blob) > 0 {
		item.Blob = &blob[0]
	}
	result, _, callErr := procCredWrite.Call(uintptr(unsafe.Pointer(&item)), 0)
	if result == 0 {
		return fmt.Errorf("credential write: %w", callErr)
	}
	return nil
}
func (platformStore) Get(name string) (string, error) {
	targetName, _ := windows.UTF16PtrFromString(target(name))
	var item *credential
	result, _, callErr := procCredRead.Call(uintptr(unsafe.Pointer(targetName)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&item)))
	if result == 0 {
		if errors.Is(callErr, errorNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("credential read: %w", callErr)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(item)))
	if item.BlobSize == 0 {
		return "", nil
	}
	bytes := unsafe.Slice(item.Blob, item.BlobSize)
	return string(bytes), nil
}
func (platformStore) Delete(name string) error {
	targetName, _ := windows.UTF16PtrFromString(target(name))
	result, _, callErr := procCredDelete.Call(uintptr(unsafe.Pointer(targetName)), credTypeGeneric, 0)
	if result == 0 && !errors.Is(callErr, errorNotFound) {
		return fmt.Errorf("credential delete: %w", callErr)
	}
	return nil
}
