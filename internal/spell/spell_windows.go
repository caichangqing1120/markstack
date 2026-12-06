//go:build windows

package spell

import (
	"context"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32                   = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
	clsidSpellFactory       = windows.GUID{Data1: 0x7AB36653, Data2: 0x1796, Data3: 0x484B, Data4: [8]byte{0xBD, 0xFA, 0xE7, 0x4F, 0x1D, 0xB7, 0xC1, 0xDC}}
	iidISpellCheckerFactory = windows.GUID{Data1: 0x8E018A9D, Data2: 0x2415, Data3: 0x4677, Data4: [8]byte{0xBF, 0x08, 0x79, 0x4E, 0xA6, 0x1F, 0x94, 0xBB}}
)

type comObject struct {
	vtbl *[16]uintptr
}

func vtblEntry(obj *comObject, index int) uintptr {
	return obj.vtbl[index]
}

func comRelease(obj *comObject) {
	if obj != nil {
		_, _, _ = syscall.SyscallN(vtblEntry(obj, 2), uintptr(unsafe.Pointer(obj)))
	}
}

type windowsChecker struct {
	mu      sync.Mutex
	dict    *userDictionary
	checker *comObject // ISpellChecker*
}

func newPlatformChecker(dict *userDictionary) Checker {
	// COINIT_MULTITHREADED = 0x0
	_, _, _ = procCoInitializeEx.Call(0, 0)
	var factory *comObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidSpellFactory)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidISpellCheckerFactory)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if int32(hr) < 0 || factory == nil {
		return &unavailableChecker{reason: "ISpellChecker COM unavailable", dict: dict}
	}
	defer comRelease(factory)

	langPtr, err := windows.UTF16PtrFromString("en-US")
	if err != nil {
		return &unavailableChecker{reason: "ISpellChecker lang error", dict: dict}
	}
	// ISpellCheckerFactory::CreateSpellChecker is vtable slot 5 (IUnknown 0..2, SupportedLanguages 3, IsSupported 4, CreateSpellChecker 5).
	var checker *comObject
	hr, _, _ = syscall.SyscallN(vtblEntry(factory, 5), uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(langPtr)), uintptr(unsafe.Pointer(&checker)))
	if int32(hr) < 0 || checker == nil {
		return &unavailableChecker{reason: "ISpellChecker en-US unavailable", dict: dict}
	}
	return &windowsChecker{dict: dict, checker: checker}
}

func (c *windowsChecker) Available() bool { return c.checker != nil }
func (c *windowsChecker) Backend() string { return "ISpellChecker" }

func (c *windowsChecker) Check(ctx context.Context, text string, _ string) []Misspelling {
	tokens := ExtractLatinTokens(text)
	if len(tokens) == 0 || c.checker == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, _, _ = procCoInitializeEx.Call(0, 0)
	var out []Misspelling
	for _, tok := range tokens {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		if c.dict.contains(tok.Word) {
			continue
		}
		wPtr, err := windows.UTF16PtrFromString(tok.Word)
		if err != nil {
			continue
		}
		// ISpellChecker::Check is vtable slot 4 (0..2 IUnknown, 3 get_LanguageTag, 4 Check).
		var enumErrors *comObject
		hr, _, _ := syscall.SyscallN(vtblEntry(c.checker, 4), uintptr(unsafe.Pointer(c.checker)), uintptr(unsafe.Pointer(wPtr)), uintptr(unsafe.Pointer(&enumErrors)))
		if int32(hr) < 0 || enumErrors == nil {
			continue
		}
		// IEnumSpellingError::Next is vtable slot 3.
		var spErr *comObject
		hrNext, _, _ := syscall.SyscallN(vtblEntry(enumErrors, 3), uintptr(unsafe.Pointer(enumErrors)), uintptr(unsafe.Pointer(&spErr)))
		if hrNext == 0 && spErr != nil {
			out = append(out, Misspelling{Start: tok.Start, End: tok.End, Word: tok.Word})
			comRelease(spErr)
		}
		comRelease(enumErrors)
	}
	return out
}

func (c *windowsChecker) Suggest(word, _ string) []string {
	if word == "" || c.checker == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, _, _ = procCoInitializeEx.Call(0, 0)
	wPtr, err := windows.UTF16PtrFromString(word)
	if err != nil {
		return nil
	}
	// ISpellChecker::Suggest is vtable slot 5.
	var enumStr *comObject
	hr, _, _ := syscall.SyscallN(vtblEntry(c.checker, 5), uintptr(unsafe.Pointer(c.checker)), uintptr(unsafe.Pointer(wPtr)), uintptr(unsafe.Pointer(&enumStr)))
	if int32(hr) < 0 || enumStr == nil {
		return nil
	}
	defer comRelease(enumStr)
	var out []string
	for len(out) < 6 {
		var sPtr *uint16
		var fetched uint32
		hrNext, _, _ := syscall.SyscallN(vtblEntry(enumStr, 3), uintptr(unsafe.Pointer(enumStr)), 1, uintptr(unsafe.Pointer(&sPtr)), uintptr(unsafe.Pointer(&fetched)))
		if hrNext != 0 || fetched == 0 || sPtr == nil {
			break
		}
		out = append(out, windows.UTF16PtrToString(sPtr))
		_, _, _ = procCoTaskMemFree.Call(uintptr(unsafe.Pointer(sPtr)))
	}
	return out
}

func (c *windowsChecker) Learn(word string) error {
	if word != "" && c.checker != nil {
		c.mu.Lock()
		runtime.LockOSThread()
		_, _, _ = procCoInitializeEx.Call(0, 0)
		if wPtr, err := windows.UTF16PtrFromString(word); err == nil {
			// ISpellChecker::Add is vtable slot 6.
			_, _, _ = syscall.SyscallN(vtblEntry(c.checker, 6), uintptr(unsafe.Pointer(c.checker)), uintptr(unsafe.Pointer(wPtr)))
		}
		runtime.UnlockOSThread()
		c.mu.Unlock()
	}
	return c.dict.learn(word)
}

func (c *windowsChecker) Ignore(word string) {
	c.dict.ignore(word)
}
