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

const (
	coinitMultithreaded  uintptr = 0x0
	hresultOK            uint32  = 0x00000000
	hresultFalse         uint32  = 0x00000001
	rpcEChangedMode      uint32  = 0x80010106
	correctiveActionNone uint32  = 0
)

var (
	ole32                   = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32.NewProc("CoUninitialize")
	procCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
	clsidSpellFactory       = windows.GUID{Data1: 0x7AB36653, Data2: 0x1796, Data3: 0x484B, Data4: [8]byte{0xBD, 0xFA, 0xE7, 0x4F, 0x1D, 0xB7, 0xC1, 0xDC}}
	iidISpellCheckerFactory = windows.GUID{Data1: 0x8E018A9D, Data2: 0x2415, Data3: 0x4677, Data4: [8]byte{0xBF, 0x08, 0x79, 0x4E, 0xA6, 0x1F, 0x94, 0xBB}}

	winSpellWorkerMu   sync.Mutex
	winSpellWorkerInst *winCOMWorker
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

// winCOMWorker owns a single OS-thread-locked COM apartment and ISpellChecker
// instance so caller threads (including the UI STA thread) never have their
// COM state mutated or refcounts leaked.
type winCOMWorker struct {
	ch      chan func(*comObject)
	checker *comObject
}

func (w *winCOMWorker) do(fn func(*comObject)) {
	done := make(chan struct{})
	w.ch <- func(checker *comObject) {
		defer close(done)
		fn(checker)
	}
	<-done
}

func getWinSpellWorker() *winCOMWorker {
	winSpellWorkerMu.Lock()
	defer winSpellWorkerMu.Unlock()
	if winSpellWorkerInst != nil {
		return winSpellWorkerInst
	}
	ready := make(chan *comObject, 1)
	ch := make(chan func(*comObject))
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
		code := uint32(hr)
		if code == hresultOK || code == hresultFalse {
			defer func() { _, _, _ = procCoUninitialize.Call() }()
		} else if int32(hr) < 0 && code != rpcEChangedMode {
			ready <- nil
			return
		}
		checker := createWinSpellChecker()
		ready <- checker
		if checker == nil {
			return
		}
		defer comRelease(checker)
		for fn := range ch {
			fn(checker)
		}
	}()
	checker := <-ready
	if checker == nil {
		close(ch)
		return nil
	}
	winSpellWorkerInst = &winCOMWorker{ch: ch, checker: checker}
	return winSpellWorkerInst
}

func createWinSpellChecker() *comObject {
	var factory *comObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidSpellFactory)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidISpellCheckerFactory)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if int32(hr) < 0 || factory == nil {
		return nil
	}
	defer comRelease(factory)

	langPtr, err := windows.UTF16PtrFromString("en-US")
	if err != nil {
		return nil
	}
	// ISpellCheckerFactory::CreateSpellChecker is vtable slot 5 (IUnknown 0..2, SupportedLanguages 3, IsSupported 4, CreateSpellChecker 5).
	var checker *comObject
	hr, _, _ = syscall.SyscallN(vtblEntry(factory, 5), uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(langPtr)), uintptr(unsafe.Pointer(&checker)))
	if int32(hr) < 0 || checker == nil {
		return nil
	}
	return checker
}

type windowsChecker struct {
	dict   *userDictionary
	worker *winCOMWorker
}

func newPlatformChecker(dict *userDictionary) Checker {
	worker := getWinSpellWorker()
	if worker == nil {
		return &unavailableChecker{reason: "ISpellChecker COM unavailable", dict: dict}
	}
	return &windowsChecker{dict: dict, worker: worker}
}

func (c *windowsChecker) Available() bool { return c.worker != nil }
func (c *windowsChecker) Backend() string { return "ISpellChecker" }

func (c *windowsChecker) Check(ctx context.Context, text string, _ string) []Misspelling {
	tokens := ExtractLatinTokens(text)
	if len(tokens) == 0 || c.worker == nil {
		return nil
	}
	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	var out []Misspelling
	c.worker.do(func(checker *comObject) {
		for _, tok := range tokens {
			if ctx != nil && ctx.Err() != nil {
				return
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
			hr, _, _ := syscall.SyscallN(vtblEntry(checker, 4), uintptr(unsafe.Pointer(checker)), uintptr(unsafe.Pointer(wPtr)), uintptr(unsafe.Pointer(&enumErrors)))
			if int32(hr) < 0 || enumErrors == nil {
				continue
			}
			if hasActionableSpellingError(enumErrors) {
				out = append(out, Misspelling{Start: tok.Start, End: tok.End, Word: tok.Word})
			}
			comRelease(enumErrors)
		}
	})
	return out
}

func hasActionableSpellingError(enumErrors *comObject) bool {
	for {
		// IEnumSpellingError::Next is vtable slot 3.
		var spErr *comObject
		hrNext, _, _ := syscall.SyscallN(vtblEntry(enumErrors, 3), uintptr(unsafe.Pointer(enumErrors)), uintptr(unsafe.Pointer(&spErr)))
		if hrNext != 0 || spErr == nil {
			return false
		}
		// ISpellingError::get_CorrectiveAction is vtable slot 5 (0..2 IUnknown, 3 StartIndex, 4 Length, 5 CorrectiveAction).
		var action uint32
		hrAct, _, _ := syscall.SyscallN(vtblEntry(spErr, 5), uintptr(unsafe.Pointer(spErr)), uintptr(unsafe.Pointer(&action)))
		comRelease(spErr)
		if int32(hrAct) >= 0 && action != correctiveActionNone {
			return true
		}
	}
}

func (c *windowsChecker) Suggest(word, _ string) []string {
	if word == "" || c.worker == nil {
		return nil
	}
	wPtr, err := windows.UTF16PtrFromString(word)
	if err != nil {
		return nil
	}
	var out []string
	c.worker.do(func(checker *comObject) {
		// ISpellChecker::Suggest is vtable slot 5.
		var enumStr *comObject
		hr, _, _ := syscall.SyscallN(vtblEntry(checker, 5), uintptr(unsafe.Pointer(checker)), uintptr(unsafe.Pointer(wPtr)), uintptr(unsafe.Pointer(&enumStr)))
		if int32(hr) < 0 || enumStr == nil {
			return
		}
		defer comRelease(enumStr)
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
	})
	return out
}

func (c *windowsChecker) Learn(word string) error {
	if word != "" && c.worker != nil {
		if wPtr, err := windows.UTF16PtrFromString(word); err == nil {
			c.worker.do(func(checker *comObject) {
				// ISpellChecker::Add is vtable slot 6.
				_, _, _ = syscall.SyscallN(vtblEntry(checker, 6), uintptr(unsafe.Pointer(checker)), uintptr(unsafe.Pointer(wPtr)))
			})
		}
	}
	return c.dict.learn(word)
}

func (c *windowsChecker) Ignore(word string) {
	c.dict.ignore(word)
}
