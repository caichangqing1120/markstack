package spell

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
)

func TestExtractLatinTokensSkipsMarkdownConstructsAndCJK(t *testing.T) {
	md := `---
title: FrontMatterKeyBadzz
author: someAuthorzz
---

# 中文标题 with English word

普通中文与 recieve 混排，跳过 ` + "`badcodezz`" + `、公式 $alpha_beta + badmathzz$ 与链接 [label](https://exmplezz.com/badpath)。
还有 [[wikilinkzz#badsec]]、脚注[^fnzz]、HTML <span data-x="badattrzz">inside</span> &nbsp; 实体、mailto:foo@barzz.com、camelCasezz、snake_casezz、PDF、v2、\textbf。

` + "```go\nfunc badfunczz() {}\n```\n" + `
$$
\sum badblockmathzz
$$

Contraction don't and right-quote it’s stay intact.
`
	toks := ExtractLatinTokens(md)
	var words []string
	for _, tok := range toks {
		if md[tok.Start:tok.End] != tok.Word {
			t.Fatalf("byte span mismatch: %q vs %q", md[tok.Start:tok.End], tok.Word)
		}
		words = append(words, tok.Word)
	}
	for _, mustInclude := range []string{"with", "English", "word", "recieve", "label", "inside", "Contraction", "don't", "it’s", "stay", "intact"} {
		if !slices.Contains(words, mustInclude) {
			t.Errorf("expected token %q in %v", mustInclude, words)
		}
	}
	for _, mustSkip := range []string{"FrontMatterKeyBadzz", "badcodezz", "badmathzz", "exmplezz", "badpath", "wikilinkzz", "badsec", "fnzz", "badattrzz", "nbsp", "barzz", "camelCasezz", "snake_casezz", "PDF", "badfunczz", "badblockmathzz", "textbf"} {
		if slices.Contains(words, mustSkip) {
			t.Errorf("should have skipped %q, got %v", mustSkip, words)
		}
	}
}

func TestCachedCheckerAndUserDictionary(t *testing.T) {
	dictPath := filepath.Join(t.TempDir(), "dict.txt")
	mock := NewMockChecker(map[string]bool{"hello": true, "world": true}, map[string][]string{"recieve": {"receive"}})
	mock.dict = newUserDictionary(dictPath)
	cached := NewCachedChecker(mock, 32)

	res := cached.Check(context.Background(), "hello recieve world", "en")
	if len(res) != 1 || res[0].Word != "recieve" {
		t.Fatalf("got %+v, want [recieve]", res)
	}
	if sugg := cached.Suggest("recieve", "en"); len(sugg) != 1 || sugg[0] != "receive" {
		t.Fatalf("suggest = %v", sugg)
	}
	cached.Ignore("recieve")
	if got := cached.Check(context.Background(), "hello recieve world", "en"); len(got) != 0 {
		t.Fatalf("expected cache invalidated after Ignore, got %+v", got)
	}
	if err := cached.Learn("markstack"); err != nil {
		t.Fatal(err)
	}
	reloaded := newUserDictionary(dictPath)
	if !reloaded.contains("MarkStack") {
		t.Fatal("learned word did not persist across reload")
	}
}

func TestPlatformCheckerSmoke(t *testing.T) {
	ch := NewSystemChecker(filepath.Join(t.TempDir(), "dict.txt"))
	t.Logf("GOOS=%s backend=%s available=%v", runtime.GOOS, ch.Backend(), ch.Available())
	if !ch.Available() {
		if runtime.GOOS == "linux" {
			// Graceful degradation when libhunspell / en_US dict is absent.
			if got := ch.Check(context.Background(), "recieve", "en"); len(got) != 0 {
				t.Fatalf("unavailable checker returned %+v", got)
			}
			return
		}
		t.Logf("platform spell checker unavailable in this environment: %s", ch.Backend())
		return
	}
	bad := ch.Check(context.Background(), "中文 hello xyzqwertybadword world", "en")
	found := false
	for _, m := range bad {
		if m.Word == "hello" || m.Word == "world" {
			t.Fatalf("valid English word flagged as misspelled: %+v", m)
		}
		if m.Word == "xyzqwertybadword" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected xyzqwertybadword flagged, got %+v", bad)
	}
	if sugg := ch.Suggest("recieve", "en"); len(sugg) > 0 {
		t.Logf("suggestions for recieve: %v", sugg)
	}
}

func TestPlatformCheckerSuggestMultibyteUTF16DoesNotCrash(t *testing.T) {
	// Regression test for macOS NSSpellChecker NSRangeException when UTF-8 byte
	// length exceeds UTF-16 code unit length (e.g. U+2019 curly apostrophe).
	ch := NewSystemChecker(filepath.Join(t.TempDir(), "dict.txt"))
	if !ch.Available() {
		t.Skipf("platform spell checker unavailable: %s", ch.Backend())
	}
	for _, word := range []string{"don’tt", "it’ss", "wouldn’tt", "caféé", "😀badword", "a\x00bc"} {
		_ = ch.Suggest(word, "en")
	}
	if bad := ch.Check(context.Background(), "We don’tt want crashes on it’ss.", "en"); len(bad) == 0 {
		t.Logf("note: platform dictionary accepted curly-apostrophe typos: %v", bad)
	}
}

func TestPlatformCheckerConcurrentGoroutinePreemptionStress(t *testing.T) {
	// Regression test for libobjc NSAutoreleasePool pthread affinity & process-global
	// NSSpellChecker.sharedSpellChecker serialization across concurrent goroutines/checkers.
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ch := NewSystemChecker(filepath.Join(t.TempDir(), "dict.txt"))
			if !ch.Available() {
				return
			}
			for range 25 {
				runtime.Gosched()
				_ = ch.Check(context.Background(), "中文 paragraph with recieve and teh typos across words", "en")
				_ = ch.Suggest("recieve", "en")
			}
		}(g)
	}
	wg.Wait()
}

func TestNewRawSystemCheckerIsNotCachedChecker(t *testing.T) {
	dictPath := filepath.Join(t.TempDir(), "dict.txt")
	raw := NewRawSystemChecker(dictPath)
	if raw == nil {
		t.Fatal("NewRawSystemChecker returned nil")
	}
	if _, isCached := raw.(*CachedChecker); isCached {
		t.Fatalf("NewRawSystemChecker unexpectedly returned *CachedChecker: %T", raw)
	}
	if raw.Backend() == "" {
		t.Fatal("expected non-empty backend name from raw checker")
	}
	// Legacy NewSystemChecker remains wrapped for backward compatibility.
	legacy := NewSystemChecker(dictPath)
	if _, isCached := legacy.(*CachedChecker); !isCached {
		t.Fatalf("NewSystemChecker expected *CachedChecker, got %T", legacy)
	}
	if err := raw.Learn("markstackraw"); err != nil {
		t.Fatalf("raw.Learn failed: %v", err)
	}
	raw.Ignore("ignoredraw")
}
