//go:build darwin

package main

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ebitengine/purego/objc"
)

func TestClipboardHTMLHeadlessGuard(t *testing.T) {
	loadsBefore := darwinClipboardAppKitLoads.Load()
	callsBefore := darwinClipboardReadCalls.Load()

	t.Run("testing_guard_without_headless_env", func(t *testing.T) {
		t.Setenv("VIVA_HEADLESS", "")
		if got := osReadClipboardHTML(); got != "" {
			t.Fatalf("osReadClipboardHTML() = %q, want empty under testing.Testing()", got)
		}
		if got := darwinClipboardAppKitLoads.Load(); got != loadsBefore {
			t.Fatalf("AppKit load count changed under testing guard: before=%d after=%d", loadsBefore, got)
		}
		if got := darwinClipboardReadCalls.Load(); got != callsBefore {
			t.Fatalf("clipboard read call count changed under testing guard: before=%d after=%d", callsBefore, got)
		}
	})

	t.Run("viva_headless_env_guard", func(t *testing.T) {
		t.Setenv("VIVA_HEADLESS", "1")
		if got := osReadClipboardHTML(); got != "" {
			t.Fatalf("osReadClipboardHTML() = %q, want empty under VIVA_HEADLESS=1", got)
		}
		if got := darwinClipboardAppKitLoads.Load(); got != loadsBefore {
			t.Fatalf("AppKit load count changed under VIVA_HEADLESS=1: before=%d after=%d", loadsBefore, got)
		}
		if got := darwinClipboardReadCalls.Load(); got != callsBefore {
			t.Fatalf("clipboard read call count changed under VIVA_HEADLESS=1: before=%d after=%d", callsBefore, got)
		}
	})
}

func TestClipboardHTMLSanitizeBytes(t *testing.T) {
	t.Run("empty_and_non_positive_limit", func(t *testing.T) {
		if got := truncateValidUTF8HTML(nil, darwinClipboardHTMLMaxBytes); got != "" {
			t.Fatalf("nil input = %q, want empty", got)
		}
		if got := truncateValidUTF8HTML([]byte{}, darwinClipboardHTMLMaxBytes); got != "" {
			t.Fatalf("empty input = %q, want empty", got)
		}
		if got := truncateValidUTF8HTML([]byte("<p>ok</p>"), 0); got != "" {
			t.Fatalf("zero limit = %q, want empty", got)
		}
		if got := truncateValidUTF8HTML([]byte("<p>ok</p>"), -1); got != "" {
			t.Fatalf("negative limit = %q, want empty", got)
		}
	})

	t.Run("valid_utf8_within_limit", func(t *testing.T) {
		want := "<p><strong>你好 MarkStack</strong> &amp; <em>Purego</em> 🚀</p>"
		got := truncateValidUTF8HTML([]byte(want), darwinClipboardHTMLMaxBytes)
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("invalid_utf8_sequences_return_empty", func(t *testing.T) {
		cases := []struct {
			name     string
			input    []byte
			maxBytes int
		}{
			{
				name:     "ff_fe",
				input:    []byte{0xff, 0xfe},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "embedded_ff_fe",
				input:    []byte("<p>hello\xff\xfeworld</p>"),
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "truncated_2byte",
				input:    []byte{0xc3},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "truncated_3byte",
				input:    []byte{'<', 'p', '>', 0xe4, 0xb8},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "truncated_4byte",
				input:    []byte{0xf0, 0x9f, 0x98},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "overlong_2byte",
				input:    []byte{0xc0, 0xaf},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "overlong_3byte",
				input:    []byte{0xe0, 0x80, 0xaf},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "utf16_surrogate",
				input:    []byte{0xed, 0xa0, 0x80},
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "standalone_continuation",
				input:    []byte("abc\x80def"),
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
			{
				name:     "orphaned_continuations_straddling_limit",
				input:    append(bytes.Repeat([]byte("a"), 10), 0x80, 0x80, 'b'),
				maxBytes: 11,
			},
			{
				name:     "overlong_straddling_limit",
				input:    append(bytes.Repeat([]byte("a"), 10), 0xc0, 0x80, 'b'),
				maxBytes: 11,
			},
			{
				name:     "dangling_lead_before_ascii_at_limit",
				input:    append(bytes.Repeat([]byte("a"), 10), 0xe4, 'b'),
				maxBytes: 11,
			},
			{
				name:     "invalid_byte_before_4mib_limit",
				input:    append([]byte{0xff}, bytes.Repeat([]byte("a"), darwinClipboardHTMLMaxBytes)...),
				maxBytes: darwinClipboardHTMLMaxBytes,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := truncateValidUTF8HTML(tc.input, tc.maxBytes); got != "" {
					t.Fatalf("truncateValidUTF8HTML(%s) = len %d, want empty", tc.name, len(got))
				}
			})
		}
	})

	t.Run("4mib_multibyte_boundaries", func(t *testing.T) {
		const limit = darwinClipboardHTMLMaxBytes

		// Exact 4 MiB ASCII fits without truncation.
		exact := bytes.Repeat([]byte("a"), limit)
		if got := truncateValidUTF8HTML(exact, limit); len(got) != limit {
			t.Fatalf("exact 4 MiB len = %d, want %d", len(got), limit)
		}

		// 3-byte CJK rune '中' split at every alignment across the 4 MiB boundary.
		for _, prefixLen := range []int{limit - 3, limit - 2, limit - 1} {
			raw := make([]byte, 0, prefixLen+len("中文"))
			raw = append(raw, bytes.Repeat([]byte("a"), prefixLen)...)
			raw = append(raw, "中文"...)

			got := truncateValidUTF8HTML(raw, limit)
			wantLen := prefixLen
			if prefixLen == limit-3 {
				wantLen = limit // '中' ends cleanly at limit
			}
			if len(got) != wantLen {
				t.Fatalf("CJK prefixLen=%d: got len %d, want %d", prefixLen, len(got), wantLen)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("CJK prefixLen=%d: result is not valid UTF-8", prefixLen)
			}
			if got != string(raw[:wantLen]) {
				t.Fatalf("CJK prefixLen=%d: truncated content mismatch", prefixLen)
			}
		}

		// 4-byte emoji '🚀' split at every alignment across the 4 MiB boundary.
		for _, prefixLen := range []int{limit - 4, limit - 3, limit - 2, limit - 1} {
			raw := make([]byte, 0, prefixLen+len("🚀x"))
			raw = append(raw, bytes.Repeat([]byte("a"), prefixLen)...)
			raw = append(raw, "🚀x"...)

			got := truncateValidUTF8HTML(raw, limit)
			wantLen := prefixLen
			if prefixLen == limit-4 {
				wantLen = limit // '🚀' ends cleanly at limit
			}
			if len(got) != wantLen {
				t.Fatalf("emoji prefixLen=%d: got len %d, want %d", prefixLen, len(got), wantLen)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("emoji prefixLen=%d: result is not valid UTF-8", prefixLen)
			}
			if got != string(raw[:wantLen]) {
				t.Fatalf("emoji prefixLen=%d: truncated content mismatch", prefixLen)
			}
		}

		// Valid U+FFFD (3 bytes: EF BF BD) straddling the 4 MiB boundary must truncate cleanly.
		fffdRaw := make([]byte, 0, limit+8)
		fffdRaw = append(fffdRaw, bytes.Repeat([]byte("a"), limit-1)...)
		fffdRaw = append(fffdRaw, "\ufffdend"...)
		if got := truncateValidUTF8HTML(fffdRaw, limit); len(got) != limit-1 || !utf8.ValidString(got) {
			t.Fatalf("U+FFFD boundary: got len=%d valid=%v, want len=%d valid=true", len(got), utf8.ValidString(got), limit-1)
		}
	})
}

func TestClipboardHTMLPuregoIntegration(t *testing.T) {
	if os.Getenv("MARKSTACK_RUN_DARWIN_CLIPBOARD_TEST") != "1" {
		t.Skip("set MARKSTACK_RUN_DARWIN_CLIPBOARD_TEST=1 to run macOS AppKit pasteboard integration test")
	}

	api := loadDarwinClipboardBindings()
	if !api.ok {
		t.Fatalf("loadDarwinClipboardBindings() failed on darwin")
	}

	selUniqueName := objc.RegisterName("pasteboardWithUniqueName")
	selRetain := objc.RegisterName("retain")
	selRelease := objc.RegisterName("release")
	selReleaseGlobally := objc.RegisterName("releaseGlobally")
	selClearContents := objc.RegisterName("clearContents")
	selSetStringForType := objc.RegisterName("setString:forType:")
	if selUniqueName == 0 || selRetain == 0 || selRelease == 0 || selReleaseGlobally == 0 || selClearContents == 0 || selSetStringForType == 0 {
		t.Fatalf("failed to register NSPasteboard test selectors")
	}

	withPool := func(fn func()) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(api.clsAutoreleasePool), api.selAlloc), api.selInit)
		if pool == 0 {
			t.Fatalf("failed to allocate NSAutoreleasePool")
		}
		defer objc.Send[uintptr](pool, api.selDrain)
		fn()
	}

	var uniquePB objc.ID
	withPool(func() {
		uniquePB = objc.Send[objc.ID](objc.ID(api.clsPasteboard), selUniqueName)
		if uniquePB != 0 {
			objc.Send[objc.ID](uniquePB, selRetain)
		}
	})
	if uniquePB == 0 {
		t.Fatalf("[NSPasteboard pasteboardWithUniqueName] returned nil")
	}
	defer withPool(func() {
		objc.Send[uintptr](uniquePB, selReleaseGlobally)
		objc.Send[uintptr](uniquePB, selRelease)
	})

	clearUniquePB := func() {
		withPool(func() {
			objc.Send[int64](uniquePB, selClearContents)
		})
	}
	setUniquePBHTML := func(html string) {
		withPool(func() {
			objc.Send[int64](uniquePB, selClearContents)
			nsType := objc.Send[objc.ID](objc.ID(api.clsNSString), api.selStringWithUTF8, darwinPasteboardTypeHTML)
			nsVal := objc.Send[objc.ID](objc.ID(api.clsNSString), api.selStringWithUTF8, html)
			if nsType == 0 || nsVal == 0 {
				t.Fatalf("failed to create NSString for pasteboard test")
			}
			if !objc.Send[bool](uniquePB, selSetStringForType, nsVal, nsType) {
				t.Fatalf("-[NSPasteboard setString:forType:] returned false")
			}
		})
	}

	t.Run("nil_pasteboard", func(t *testing.T) {
		if got := readPasteboardHTML(0); got != "" {
			t.Fatalf("readPasteboardHTML(0) = %q, want empty", got)
		}
	})

	t.Run("missing_public_html", func(t *testing.T) {
		clearUniquePB()
		if got := readPasteboardHTML(uniquePB); got != "" {
			t.Fatalf("readPasteboardHTML(empty pb) = %q, want empty", got)
		}
	})

	t.Run("empty_html_string", func(t *testing.T) {
		setUniquePBHTML("")
		if got := readPasteboardHTML(uniquePB); got != "" {
			t.Fatalf("readPasteboardHTML(empty string) = %q, want empty", got)
		}
	})

	t.Run("utf8_zh_en_html_survives_pool_drain_and_gc", func(t *testing.T) {
		want := `<article><h1>中文标题 &amp; English Heading</h1><p><strong>加粗</strong> <code>purego</code> <a href="https://example.com">链接</a> 🚀</p></article>`
		setUniquePBHTML(want)

		got := readPasteboardHTML(uniquePB)
		// Clear pasteboard and force GC cycles after readPasteboardHTML drained its
		// NSAutoreleasePool to verify the returned Go string owns independent Go memory.
		clearUniquePB()
		runtime.GC()
		runtime.GC()

		if got != want {
			t.Fatalf("readPasteboardHTML() = %q, want %q", got, want)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("readPasteboardHTML() returned invalid UTF-8")
		}
	})

	t.Run("over_4mib_multibyte_utf8_truncation_and_gc", func(t *testing.T) {
		const limit = darwinClipboardHTMLMaxBytes
		prefix := "<p>" + strings.Repeat("a", limit-4) // len == limit - 1
		payload := prefix + strings.Repeat("中文段落🚀", 4096) + "</p>"
		setUniquePBHTML(payload)

		got := readPasteboardHTML(uniquePB)
		clearUniquePB()
		runtime.GC()
		runtime.GC()

		if len(got) > limit {
			t.Fatalf("truncated len = %d, exceeds limit %d", len(got), limit)
		}
		if len(got) != limit-1 {
			t.Fatalf("truncated len = %d, want %d (clean cut before 3-byte '中')", len(got), limit-1)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("truncated HTML is not valid UTF-8")
		}
		if got != prefix {
			t.Fatalf("truncated HTML prefix mismatch")
		}
	})

	t.Run("over_4mib_dense_cjk_html", func(t *testing.T) {
		const limit = darwinClipboardHTMLMaxBytes
		chunk := "<p>原生剪贴板零CGO测试🚀</p>"
		payload := strings.Repeat(chunk, (limit/len(chunk))+64)
		setUniquePBHTML(payload)

		got := readPasteboardHTML(uniquePB)
		clearUniquePB()
		runtime.GC()

		if len(got) == 0 || len(got) > limit {
			t.Fatalf("dense CJK truncated len = %d, want in (0, %d]", len(got), limit)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("dense CJK truncated HTML is not valid UTF-8")
		}
		if !strings.HasPrefix(payload, got) {
			t.Fatalf("dense CJK truncated HTML is not an exact prefix of input")
		}
	})
}
