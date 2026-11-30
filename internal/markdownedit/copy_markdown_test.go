package markdownedit

import (
	"errors"
	"strings"
	"testing"
)

func TestCopyMarkdownRangeKeepsWholeInlineTokens(t *testing.T) {
	for _, scenario := range []struct {
		name, source, want string
	}{
		{"bold", "Alpha **beta** tail\n", "**beta**"},
		{"link", "Alpha [beta](https://example.com) tail\n", "[beta](https://example.com)"},
		{"bold link", "Alpha **[beta](https://example.com)** tail\n", "**[beta](https://example.com)**"},
		{"BOM CRLF", "\xef\xbb\xbfAlpha **beta** tail\r\n", "**beta**"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := []byte(scenario.source)
			block := Parse(source)[0]
			got, err := CopyMarkdownRange(source, block, len("Alpha "), len("Alpha beta"))
			if err != nil || got != scenario.want {
				t.Fatalf("CopyMarkdownRange = %q, %v; want %q", got, err, scenario.want)
			}
		})
	}
}

func TestCopyMarkdownRangeRejectsPartialLinkAndStaleSource(t *testing.T) {
	source := []byte("Alpha [beta](https://example.com) tail\n")
	block := Parse(source)[0]
	if got, err := CopyMarkdownRange(source, block, 7, 9); got != "[et](https://example.com)" || err != nil {
		t.Fatalf("partial link = %q, %v", got, err)
	}
	if got, err := CopyMarkdownRange([]byte("Alpha [beta](https://changed.example) tail\n"), block, 6, 10); got != "" || !errors.Is(err, ErrStaleBlock) {
		t.Fatalf("stale link = %q, %v", got, err)
	}
}

func TestCopyMarkdownRangePartialStyleAndLinkUseProvenWrapper(t *testing.T) {
	for _, scenario := range []struct {
		name, source, selected, want string
	}{
		{"bold", "Alpha **beta** tail\n", "et", "**et**"},
		{"italic", "Alpha *beta* tail\n", "et", "*et*"},
		{"underscore", "Alpha _beta_ tail\n", "et", "_et_"},
		{"nested link", "Alpha **[beta](https://example.com/path?q=1)** tail\n", "et", "**[et](https://example.com/path?q=1)**"},
		{"link title", "Alpha [beta](<https://example.com/a%20b> \"title\") tail\n", "et", "[et](<https://example.com/a%20b> \"title\")"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := []byte(scenario.source)
			block := Parse(source)[0]
			start := len("Alpha b")
			if got, err := CopyMarkdownRange(source, block, start, start+len(scenario.selected)); got != scenario.want || err != nil {
				t.Fatalf("CopyMarkdownRange = %q, %v; want %q (visible %q)", got, err, scenario.want, block.Visible)
			}
		})
	}
}

func TestCopyMarkdownRangeBoundsLongLinkTokenSearch(t *testing.T) {
	source := []byte("Alpha [beta](https://example.com/" + strings.Repeat("a", maxCopyMarkdownTokenBytes) + ") tail\n")
	block := Parse(source)[0]
	if got, err := CopyMarkdownRange(source, block, 7, 9); got != "" || !errors.Is(err, ErrReadOnlyBlock) {
		t.Fatalf("oversized token = %q, %v", got, err)
	}
}

func BenchmarkCopyMarkdownRangeLongLink(b *testing.B) {
	source := []byte("Alpha [beta](https://example.com/" + strings.Repeat("a", maxCopyMarkdownTokenBytes) + ") tail\n")
	block := Parse(source)[0]
	b.ResetTimer()
	for range b.N {
		_, _ = CopyMarkdownRange(source, block, 7, 9)
	}
}
