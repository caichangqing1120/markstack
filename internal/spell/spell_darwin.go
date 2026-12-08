//go:build darwin

package spell

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type nsRange struct {
	Location uint64
	Length   uint64
}

type darwinChecker struct {
	dict     *userDictionary
	shared   objc.ID
	nsStr    objc.Class
	selUTF8  objc.SEL
	selCStr  objc.SEL
	selCheck objc.SEL
	selGuess objc.SEL
	selCount objc.SEL
	selObjAt objc.SEL
	selLearn objc.SEL
	selPool  objc.SEL
	selAlloc objc.SEL
	selInit  objc.SEL
	selDrain objc.SEL
	poolCls  objc.Class
	ok       bool
}

var (
	appKitOnce     sync.Once
	darwinGlobalMu sync.Mutex // NSSpellChecker.sharedSpellChecker is process-global in AppKit
)

func newPlatformChecker(dict *userDictionary) Checker {
	darwinGlobalMu.Lock()
	defer darwinGlobalMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	appKitOnce.Do(func() {
		_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	})
	cls := objc.GetClass("NSSpellChecker")
	nsStr := objc.GetClass("NSString")
	poolCls := objc.GetClass("NSAutoreleasePool")
	if cls == 0 || nsStr == 0 || poolCls == 0 {
		return &unavailableChecker{reason: "NSSpellChecker unavailable", dict: dict}
	}
	selShared := objc.RegisterName("sharedSpellChecker")
	selAlloc := objc.RegisterName("alloc")
	selInit := objc.RegisterName("init")
	selDrain := objc.RegisterName("drain")

	pool := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(poolCls), selAlloc), selInit)
	shared := objc.Send[objc.ID](objc.ID(cls), selShared)
	objc.Send[uintptr](pool, selDrain)
	if shared == 0 {
		return &unavailableChecker{reason: "NSSpellChecker unavailable", dict: dict}
	}
	return &darwinChecker{
		dict:     dict,
		shared:   shared,
		nsStr:    nsStr,
		poolCls:  poolCls,
		selUTF8:  objc.RegisterName("stringWithUTF8String:"),
		selCStr:  objc.RegisterName("UTF8String"),
		selCheck: objc.RegisterName("checkSpellingOfString:startingAt:language:wrap:inSpellDocumentWithTag:wordCount:"),
		selGuess: objc.RegisterName("guessesForWordRange:inString:language:inSpellDocumentWithTag:"),
		selCount: objc.RegisterName("count"),
		selObjAt: objc.RegisterName("objectAtIndex:"),
		selLearn: objc.RegisterName("learnWord:"),
		selAlloc: selAlloc,
		selInit:  selInit,
		selDrain: selDrain,
		ok:       true,
	}
}

func (c *darwinChecker) Available() bool { return c.ok }
func (c *darwinChecker) Backend() string { return "NSSpellChecker" }

func (c *darwinChecker) makeNSString(s string) objc.ID {
	return objc.Send[objc.ID](objc.ID(c.nsStr), c.selUTF8, s)
}

func (c *darwinChecker) langOrDefault(lang string) string {
	if lang == "" {
		return "en"
	}
	return lang
}

func (c *darwinChecker) Check(ctx context.Context, text string, lang string) []Misspelling {
	if !c.ok {
		return nil
	}
	tokens := ExtractLatinTokens(text)
	if len(tokens) == 0 {
		return nil
	}
	darwinGlobalMu.Lock()
	defer darwinGlobalMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(c.poolCls), c.selAlloc), c.selInit)
	defer objc.Send[uintptr](pool, c.selDrain)

	nsLang := c.makeNSString(c.langOrDefault(lang))
	var out []Misspelling
	for _, tok := range tokens {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		if c.dict.contains(tok.Word) {
			continue
		}
		nsWord := c.makeNSString(tok.Word)
		if nsWord == 0 {
			continue
		}
		var wordCount int64
		rng := objc.Send[nsRange](c.shared, c.selCheck, nsWord, int64(0), nsLang, false, int64(0), &wordCount)
		if rng.Length > 0 {
			out = append(out, Misspelling{Start: tok.Start, End: tok.End, Word: tok.Word})
		}
	}
	return out
}

func (c *darwinChecker) Suggest(word, lang string) []string {
	if !c.ok || word == "" || strings.IndexByte(word, 0) >= 0 {
		return nil
	}
	utf16Len := uint64(len(utf16.Encode([]rune(word))))
	if utf16Len == 0 {
		return nil
	}
	darwinGlobalMu.Lock()
	defer darwinGlobalMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(c.poolCls), c.selAlloc), c.selInit)
	defer objc.Send[uintptr](pool, c.selDrain)

	nsWord := c.makeNSString(word)
	if nsWord == 0 {
		return nil
	}
	nsLang := c.makeNSString(c.langOrDefault(lang))
	arr := objc.Send[objc.ID](c.shared, c.selGuess, nsRange{Location: 0, Length: utf16Len}, nsWord, nsLang, int64(0))
	if arr == 0 {
		return nil
	}
	count := objc.Send[uint64](arr, c.selCount)
	limit := min(count, 6)
	out := make([]string, 0, limit)
	for i := range limit {
		item := objc.Send[objc.ID](arr, c.selObjAt, i)
		if item == 0 {
			continue
		}
		s := objc.Send[string](item, c.selCStr)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c *darwinChecker) Learn(word string) error {
	if c.ok && word != "" && strings.IndexByte(word, 0) < 0 {
		darwinGlobalMu.Lock()
		runtime.LockOSThread()
		pool := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(c.poolCls), c.selAlloc), c.selInit)
		if nsWord := c.makeNSString(word); nsWord != 0 {
			objc.Send[uintptr](c.shared, c.selLearn, nsWord)
		}
		objc.Send[uintptr](pool, c.selDrain)
		runtime.UnlockOSThread()
		darwinGlobalMu.Unlock()
	}
	return c.dict.learn(word)
}

func (c *darwinChecker) Ignore(word string) {
	c.dict.ignore(word)
}
