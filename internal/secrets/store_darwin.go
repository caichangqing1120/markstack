package secrets

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type keychainStore struct{ namespace string }
type keychainAPI struct {
	stringCreate                 func(uintptr, *byte, int, uint32, uint8) uintptr
	dataCreate                   func(uintptr, *byte, int) uintptr
	dataLength                   func(uintptr) int
	dataBytes                    func(uintptr) *byte
	dictionaryCreate             func(uintptr, int, uintptr, uintptr) uintptr
	dictionarySet                func(uintptr, uintptr, uintptr)
	release                      func(uintptr)
	copyPointer                  func(*uintptr, uintptr, uintptr) uintptr
	copyMatching                 func(uintptr, *uintptr) int32
	add                          func(uintptr, *uintptr) int32
	update                       func(uintptr, uintptr) int32
	delete                       func(uintptr) int32
	keys                         map[string]uintptr
	keyCallbacks, valueCallbacks uintptr
}

var keychainOnce sync.Once
var keychainFunctions *keychainAPI
var keychainInitError error

func newNative(namespace string) Store { return keychainStore{namespace: digest(namespace)} }

func loadKeychain() (*keychainAPI, error) {
	keychainOnce.Do(func() {
		security, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			keychainInitError = ErrUnavailable
			return
		}
		core, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			keychainInitError = ErrUnavailable
			return
		}
		api := &keychainAPI{keys: make(map[string]uintptr)}
		functions := []struct {
			lib    uintptr
			name   string
			target any
		}{
			{core, "CFStringCreateWithBytes", &api.stringCreate}, {core, "CFDataCreate", &api.dataCreate}, {core, "CFDataGetLength", &api.dataLength}, {core, "CFDataGetBytePtr", &api.dataBytes},
			{core, "CFDictionaryCreateMutable", &api.dictionaryCreate}, {core, "CFDictionarySetValue", &api.dictionarySet}, {core, "CFRelease", &api.release},
			{core, "memcpy", &api.copyPointer},
			{security, "SecItemCopyMatching", &api.copyMatching}, {security, "SecItemAdd", &api.add}, {security, "SecItemUpdate", &api.update}, {security, "SecItemDelete", &api.delete},
		}
		for _, f := range functions {
			pointer, err := purego.Dlsym(f.lib, f.name)
			if err != nil {
				keychainInitError = ErrUnavailable
				return
			}
			purego.RegisterFunc(f.target, pointer)
		}
		for _, name := range []string{"kSecClass", "kSecClassGenericPassword", "kSecAttrService", "kSecAttrAccount", "kSecValueData", "kSecReturnData", "kSecMatchLimit", "kSecMatchLimitOne", "kSecUseAuthenticationUI", "kSecUseAuthenticationUIFail"} {
			pointer, err := purego.Dlsym(security, name)
			if err != nil {
				keychainInitError = ErrUnavailable
				return
			}
			var value uintptr
			api.copyPointer(&value, pointer, unsafe.Sizeof(value))
			api.keys[name] = value
		}
		for _, name := range []string{"kCFBooleanTrue"} {
			pointer, err := purego.Dlsym(core, name)
			if err != nil {
				keychainInitError = ErrUnavailable
				return
			}
			var value uintptr
			api.copyPointer(&value, pointer, unsafe.Sizeof(value))
			api.keys[name] = value
		}
		api.keyCallbacks, err = purego.Dlsym(core, "kCFTypeDictionaryKeyCallBacks")
		if err != nil {
			keychainInitError = ErrUnavailable
			return
		}
		api.valueCallbacks, err = purego.Dlsym(core, "kCFTypeDictionaryValueCallBacks")
		if err != nil {
			keychainInitError = ErrUnavailable
			return
		}
		keychainFunctions = api
	})
	return keychainFunctions, keychainInitError
}
func (api *keychainAPI) dictionary() uintptr {
	return api.dictionaryCreate(0, 0, api.keyCallbacks, api.valueCallbacks)
}
func (api *keychainAPI) set(dict uintptr, key string, value uintptr) {
	api.dictionarySet(dict, api.keys[key], value)
}
func (api *keychainAPI) stringValue(value string) uintptr {
	data := []byte(value)
	var first *byte
	if len(data) > 0 {
		first = &data[0]
	}
	result := api.stringCreate(0, first, len(data), 0x08000100, 0)
	runtime.KeepAlive(data)
	return result
}
func (store keychainStore) query(api *keychainAPI, key string) uintptr {
	query := api.dictionary()
	api.set(query, "kSecClass", api.keys["kSecClassGenericPassword"])
	service, account := api.stringValue("MarkStack/"+store.namespace), api.stringValue(digest(key))
	api.set(query, "kSecAttrService", service)
	api.set(query, "kSecAttrAccount", account)
	api.release(service)
	api.release(account)
	api.set(query, "kSecUseAuthenticationUI", api.keys["kSecUseAuthenticationUIFail"])
	return query
}
func keychainError(status int32) error {
	switch status {
	case 0:
		return nil
	case -25293, -128:
		return ErrDenied
	default:
		return ErrUnavailable
	}
}
func (store keychainStore) Get(key string) (string, bool, error) {
	api, err := loadKeychain()
	if err != nil {
		return "", false, err
	}
	query := store.query(api, key)
	defer api.release(query)
	api.set(query, "kSecReturnData", api.keys["kCFBooleanTrue"])
	api.set(query, "kSecMatchLimit", api.keys["kSecMatchLimitOne"])
	var data uintptr
	status := api.copyMatching(query, &data)
	if status == -25300 {
		return "", false, nil
	}
	if status != 0 {
		return "", false, keychainError(status)
	}
	if data == 0 {
		return "", false, ErrCorrupt
	}
	defer api.release(data)
	size := api.dataLength(data)
	if size < 0 || size > MaxValueBytes {
		return "", false, ErrCorrupt
	}
	bytes := api.dataBytes(data)
	if size > 0 && bytes == nil {
		return "", false, ErrCorrupt
	}
	return string(unsafe.Slice(bytes, size)), true, nil
}
func (store keychainStore) Set(key, value string) error {
	if len(value) > MaxValueBytes {
		return ErrTooLarge
	}
	api, err := loadKeychain()
	if err != nil {
		return err
	}
	query := store.query(api, key)
	defer api.release(query)
	data := []byte(value)
	var first *byte
	if len(data) > 0 {
		first = &data[0]
	}
	secret := api.dataCreate(0, first, len(data))
	runtime.KeepAlive(data)
	if secret == 0 {
		return ErrUnavailable
	}
	defer api.release(secret)
	update := api.dictionary()
	defer api.release(update)
	api.set(update, "kSecValueData", secret)
	status := api.update(query, update)
	if status == -25300 {
		api.set(query, "kSecValueData", secret)
		status = api.add(query, nil)
	}
	return keychainError(status)
}
func (store keychainStore) Delete(key string) error {
	api, err := loadKeychain()
	if err != nil {
		return err
	}
	query := store.query(api, key)
	defer api.release(query)
	status := api.delete(query)
	if status == -25300 {
		return nil
	}
	return keychainError(status)
}
