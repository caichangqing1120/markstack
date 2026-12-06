//go:build linux

package spell

import (
	"context"
	"os"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type linuxHunspellChecker struct {
	mu      sync.Mutex
	dict    *userDictionary
	handle  uintptr
	spellFn func(uintptr, string) int32
	suggFn  func(uintptr, *uintptr, string) int32
	freeFn  func(uintptr, *uintptr, int32)
	addFn   func(uintptr, string) int32
}

func newPlatformChecker(dict *userDictionary) Checker {
	var lib uintptr
	for _, name := range []string{"libhunspell-1.7.so.0", "libhunspell-1.6.so.0", "libhunspell.so"} {
		h, err := purego.Dlopen(name, purego.RTLD_LAZY)
		if err == nil && h != 0 {
			lib = h
			break
		}
	}
	if lib == 0 {
		return &unavailableChecker{reason: "hunspell unavailable (install libhunspell & hunspell-en-us)", dict: dict}
	}
	aff, dic := findHunspellDict()
	if aff == "" || dic == "" {
		return &unavailableChecker{reason: "hunspell dictionary unavailable (install hunspell-en-us)", dict: dict}
	}
	var createFn func(string, string) uintptr
	var spellFn func(uintptr, string) int32
	var suggFn func(uintptr, *uintptr, string) int32
	var freeFn func(uintptr, *uintptr, int32)
	var addFn func(uintptr, string) int32
	purego.RegisterLibFunc(&createFn, lib, "Hunspell_create")
	purego.RegisterLibFunc(&spellFn, lib, "Hunspell_spell")
	purego.RegisterLibFunc(&suggFn, lib, "Hunspell_suggest")
	purego.RegisterLibFunc(&freeFn, lib, "Hunspell_free_list")
	purego.RegisterLibFunc(&addFn, lib, "Hunspell_add")

	h := createFn(aff, dic)
	if h == 0 {
		return &unavailableChecker{reason: "hunspell init failed", dict: dict}
	}
	return &linuxHunspellChecker{
		dict:    dict,
		handle:  h,
		spellFn: spellFn,
		suggFn:  suggFn,
		freeFn:  freeFn,
		addFn:   addFn,
	}
}

func findHunspellDict() (aff, dic string) {
	bases := []string{
		"/usr/share/hunspell/en_US",
		"/usr/share/hunspell/en_GB",
		"/usr/share/myspell/dicts/en_US",
		"/usr/local/share/hunspell/en_US",
	}
	for _, base := range bases {
		if _, e1 := os.Stat(base + ".aff"); e1 == nil {
			if _, e2 := os.Stat(base + ".dic"); e2 == nil {
				return base + ".aff", base + ".dic"
			}
		}
	}
	return "", ""
}

func (c *linuxHunspellChecker) Available() bool { return c.handle != 0 }
func (c *linuxHunspellChecker) Backend() string { return "hunspell" }

func (c *linuxHunspellChecker) Check(ctx context.Context, text string, _ string) []Misspelling {
	tokens := ExtractLatinTokens(text)
	if len(tokens) == 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Misspelling
	for _, tok := range tokens {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		if c.dict.contains(tok.Word) {
			continue
		}
		if c.spellFn(c.handle, tok.Word) == 0 {
			out = append(out, Misspelling{Start: tok.Start, End: tok.End, Word: tok.Word})
		}
	}
	return out
}

func (c *linuxHunspellChecker) Suggest(word, _ string) []string {
	if word == "" || c.handle == 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var listPtr uintptr
	n := c.suggFn(c.handle, &listPtr, word)
	if n <= 0 || listPtr == 0 {
		return nil
	}
	defer c.freeFn(c.handle, &listPtr, n)
	limit := min(int(n), 6)
	ptrs := unsafe.Slice((*uintptr)(unsafe.Pointer(listPtr)), limit)
	out := make([]string, 0, limit)
	for _, p := range ptrs {
		if p == 0 {
			continue
		}
		if s := cStringToGo(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func cStringToGo(p uintptr) string {
	var buf []byte
	for i := uintptr(0); i < 128; i++ {
		b := *(*byte)(unsafe.Pointer(p + i))
		if b == 0 {
			break
		}
		buf = append(buf, b)
	}
	return string(buf)
}

func (c *linuxHunspellChecker) Learn(word string) error {
	if word != "" && c.handle != 0 {
		c.mu.Lock()
		c.addFn(c.handle, word)
		c.mu.Unlock()
	}
	return c.dict.learn(word)
}

func (c *linuxHunspellChecker) Ignore(word string) {
	c.dict.ignore(word)
}
