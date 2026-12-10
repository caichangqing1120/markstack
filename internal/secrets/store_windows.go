package secrets

import (
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var credentialDLL = windows.NewLazySystemDLL("advapi32.dll")
var credRead = credentialDLL.NewProc("CredReadW")
var credWrite = credentialDLL.NewProc("CredWriteW")
var credDelete = credentialDLL.NewProc("CredDeleteW")
var credFree = credentialDLL.NewProc("CredFree")

// CREDENTIALW follows the SDK layout on both 32 and 64 bit Windows.
type credential struct {
	Flags, Type             uint32
	TargetName, Comment     *uint16
	LastWritten             windows.Filetime
	CredentialBlobSize      uint32
	CredentialBlob          *byte
	Persist, AttributeCount uint32
	Attributes              unsafe.Pointer
	TargetAlias, UserName   *uint16
}
type windowsRecords struct{ namespace string }

func newNative(namespace string) Store {
	return &chunkStore{raw: windowsRecords{namespace: digest(namespace)}}
}
func (store windowsRecords) target(key string) *uint16 {
	name, _ := windows.UTF16PtrFromString("MarkStack/" + store.namespace + "/" + digest(key))
	return name
}
func windowsError(err error) error {
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return ErrDenied
	}
	return ErrUnavailable
}
func (store windowsRecords) Get(key string) (string, bool, error) {
	var result *credential
	name := store.target(key)
	ok, _, err := credRead.Call(uintptr(unsafe.Pointer(name)), 1, 0, uintptr(unsafe.Pointer(&result)))
	runtime.KeepAlive(name)
	if ok == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return "", false, nil
		}
		return "", false, windowsError(err)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(result)))
	if result == nil || result.CredentialBlobSize > nativeBlobBytes || (result.CredentialBlobSize > 0 && result.CredentialBlob == nil) {
		return "", false, ErrCorrupt
	}
	return string(unsafe.Slice(result.CredentialBlob, int(result.CredentialBlobSize))), true, nil
}
func (store windowsRecords) Set(key, value string) error {
	if len(value) > nativeBlobBytes {
		return ErrTooLarge
	}
	data := []byte(value)
	item := credential{Type: 1, TargetName: store.target(key), Persist: 2, CredentialBlobSize: uint32(len(data))}
	if len(data) > 0 {
		item.CredentialBlob = &data[0]
	}
	ok, _, err := credWrite.Call(uintptr(unsafe.Pointer(&item)), 0)
	runtime.KeepAlive(data)
	runtime.KeepAlive(item)
	if ok == 0 {
		return windowsError(err)
	}
	return nil
}
func (store windowsRecords) Delete(key string) error {
	name := store.target(key)
	ok, _, err := credDelete.Call(uintptr(unsafe.Pointer(name)), 1, 0)
	runtime.KeepAlive(name)
	if ok == 0 && !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return windowsError(err)
	}
	return nil
}
