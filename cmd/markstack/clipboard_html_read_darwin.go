//go:build darwin

package main

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	darwinClipboardHTMLMaxBytes = 4 << 20
	darwinPasteboardTypeHTML    = "public.html"
	darwinAppKitFrameworkPath   = "/System/Library/Frameworks/AppKit.framework/AppKit"
)

type darwinClipboardBindings struct {
	clsPasteboard      objc.Class
	clsNSString        objc.Class
	clsAutoreleasePool objc.Class

	selGeneralPasteboard objc.SEL
	selStringForType     objc.SEL
	selStringWithUTF8    objc.SEL
	selLength            objc.SEL
	selUTF8String        objc.SEL
	selAlloc             objc.SEL
	selInit              objc.SEL
	selDrain             objc.SEL

	ok bool
}

var (
	darwinClipboardMu          sync.Mutex
	darwinClipboardOnce        sync.Once
	darwinClipboardAPI         darwinClipboardBindings
	darwinClipboardAppKitLoads atomic.Int64
	darwinClipboardReadCalls   atomic.Int64
)

func loadDarwinClipboardBindings() darwinClipboardBindings {
	darwinClipboardOnce.Do(func() {
		darwinClipboardAppKitLoads.Add(1)
		if _, err := purego.Dlopen(darwinAppKitFrameworkPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
			return
		}
		clsPasteboard := objc.GetClass("NSPasteboard")
		clsNSString := objc.GetClass("NSString")
		clsAutoreleasePool := objc.GetClass("NSAutoreleasePool")
		if clsPasteboard == 0 || clsNSString == 0 || clsAutoreleasePool == 0 {
			return
		}
		selGeneralPasteboard := objc.RegisterName("generalPasteboard")
		selStringForType := objc.RegisterName("stringForType:")
		selStringWithUTF8 := objc.RegisterName("stringWithUTF8String:")
		selLength := objc.RegisterName("length")
		selUTF8String := objc.RegisterName("UTF8String")
		selAlloc := objc.RegisterName("alloc")
		selInit := objc.RegisterName("init")
		selDrain := objc.RegisterName("drain")
		if selGeneralPasteboard == 0 ||
			selStringForType == 0 ||
			selStringWithUTF8 == 0 ||
			selLength == 0 ||
			selUTF8String == 0 ||
			selAlloc == 0 ||
			selInit == 0 ||
			selDrain == 0 {
			return
		}
		darwinClipboardAPI = darwinClipboardBindings{
			clsPasteboard:        clsPasteboard,
			clsNSString:          clsNSString,
			clsAutoreleasePool:   clsAutoreleasePool,
			selGeneralPasteboard: selGeneralPasteboard,
			selStringForType:     selStringForType,
			selStringWithUTF8:    selStringWithUTF8,
			selLength:            selLength,
			selUTF8String:        selUTF8String,
			selAlloc:             selAlloc,
			selInit:              selInit,
			selDrain:             selDrain,
			ok:                   true,
		}
	})
	return darwinClipboardAPI
}

func osReadClipboardHTML() string {
	if os.Getenv("VIVA_HEADLESS") != "" || testing.Testing() {
		return ""
	}
	return readGeneralPasteboardHTML()
}

func readGeneralPasteboardHTML() string {
	darwinClipboardReadCalls.Add(1)
	darwinClipboardMu.Lock()
	defer darwinClipboardMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	api := loadDarwinClipboardBindings()
	if !api.ok {
		return ""
	}
	poolAlloc := objc.Send[objc.ID](objc.ID(api.clsAutoreleasePool), api.selAlloc)
	if poolAlloc == 0 {
		return ""
	}
	pool := objc.Send[objc.ID](poolAlloc, api.selInit)
	if pool == 0 {
		return ""
	}
	defer objc.Send[uintptr](pool, api.selDrain)

	pb := objc.Send[objc.ID](objc.ID(api.clsPasteboard), api.selGeneralPasteboard)
	if pb == 0 {
		return ""
	}
	return readPasteboardHTMLLocked(api, pb)
}

func readPasteboardHTML(pb objc.ID) string {
	darwinClipboardReadCalls.Add(1)
	if pb == 0 {
		return ""
	}
	darwinClipboardMu.Lock()
	defer darwinClipboardMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	api := loadDarwinClipboardBindings()
	if !api.ok {
		return ""
	}
	poolAlloc := objc.Send[objc.ID](objc.ID(api.clsAutoreleasePool), api.selAlloc)
	if poolAlloc == 0 {
		return ""
	}
	pool := objc.Send[objc.ID](poolAlloc, api.selInit)
	if pool == 0 {
		return ""
	}
	defer objc.Send[uintptr](pool, api.selDrain)

	return readPasteboardHTMLLocked(api, pb)
}

func readPasteboardHTMLLocked(api darwinClipboardBindings, pb objc.ID) string {
	nsType := objc.Send[objc.ID](objc.ID(api.clsNSString), api.selStringWithUTF8, darwinPasteboardTypeHTML)
	if nsType == 0 {
		return ""
	}
	htmlStr := objc.Send[objc.ID](pb, api.selStringForType, nsType)
	if htmlStr == 0 {
		return ""
	}
	if objc.Send[uint64](htmlStr, api.selLength) == 0 {
		return ""
	}
	ptr := objc.Send[*byte](htmlStr, api.selUTF8String)
	if ptr == nil {
		return ""
	}
	// Copy into an independent Go heap slice before the enclosing NSAutoreleasePool
	// drains. Reading up to maxBytes+utf8.UTFMax preserves any complete UTF-8 rune
	// straddling the 4 MiB boundary while keeping memory strictly bounded.
	raw := copyCStringBounded(ptr, darwinClipboardHTMLMaxBytes+utf8.UTFMax)
	return truncateValidUTF8HTML(raw, darwinClipboardHTMLMaxBytes)
}

func copyCStringBounded(ptr *byte, maxLen int) []byte {
	if ptr == nil || maxLen <= 0 {
		return nil
	}
	base := unsafe.Pointer(ptr)
	n := 0
	for n < maxLen {
		if *(*byte)(unsafe.Add(base, uintptr(n))) == 0 {
			break
		}
		n++
	}
	if n == 0 {
		return nil
	}
	buf := make([]byte, n)
	copy(buf, unsafe.Slice(ptr, n))
	return buf
}

func truncateValidUTF8HTML(raw []byte, maxBytes int) string {
	if len(raw) == 0 || maxBytes <= 0 {
		return ""
	}
	trimmed := raw
	if len(trimmed) > maxBytes {
		cut := maxBytes
		if !utf8.RuneStart(raw[cut]) {
			minCut := max(0, cut-(utf8.UTFMax-1))
			for cut > minCut && !utf8.RuneStart(raw[cut]) {
				cut--
			}
			if !utf8.RuneStart(raw[cut]) {
				return ""
			}
			r, size := utf8.DecodeRune(raw[cut:])
			if (r == utf8.RuneError && size == 1) || cut+size <= maxBytes {
				return ""
			}
		}
		trimmed = raw[:cut]
	}
	if !utf8.Valid(trimmed) {
		return ""
	}
	return string(trimmed)
}
