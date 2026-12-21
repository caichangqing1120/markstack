package editoradapter

import (
	"testing"

	"github.com/vivaui/viva/text"

	"markstack/internal/grapheme"
)

func assertParity(t *testing.T, value string) {
	t.Helper()
	var ours []int
	for at := 0; at < len(value); {
		next := grapheme.Next(value, at)
		if next <= at {
			t.Fatalf("grapheme.Next(%q, %d) did not advance: %d", value, at, next)
		}
		if vivaNext := text.NextGraphemeBoundary(value, at); next != vivaNext {
			t.Fatalf("Next(%q, %d) = %d, Viva = %d", value, at, next, vivaNext)
		}
		ours = append(ours, next)
		at = next
	}
	for _, end := range ours {
		if got, want := grapheme.Previous(value, end), text.PreviousGraphemeBoundary(value, end); got != want {
			t.Fatalf("Previous(%q, %d) = %d, Viva = %d", value, end, got, want)
		}
	}
	boundaries := map[int]bool{0: true, len(value): true}
	for _, at := range ours {
		boundaries[at] = true
	}
	for i := 0; i <= len(value); i++ {
		if got, want := grapheme.Boundary(value, i), boundaries[i]; got != want {
			t.Fatalf("Boundary(%q, %d) = %v, want %v", value, i, got, want)
		}
	}
}

func TestGraphemeBoundariesMatchLockedViva(t *testing.T) {
	corpus := []string{
		"",
		"abc",
		"e\u0301x",
		"\u0915\u094D\u0915X",
		"\u0915\u094D\u0915\u094D\u0915",
		"\u0915\u093E\u0915",
		"\u0915\u094D\u200D\u0915",
		"\u0915\u094D\u093C\u0915",
		"\u0915\u094D\u094D\u0915",
		"\u0915\u093C\u094D\u0915",
		"\u0938\u094D\u0924\u094D\u0930",
		"\u0915\u094D",
		"\u094D\u0915",
		"\u0915\u094D\u0915\u094D",
		"\u0600a",
		"\u0600\u0301a",
		"\x00\u0301a",
		"a\r\nb",
		"a\rb",
		"a\nb",
		"a\x7fb",
		"a\u0085\u0301b",
		"\u200b\u0301",
		"a\xff\u0301b",
		"\xff\xfe",
		"\xc3",
		"\u0915\u093E",
		"\u0915\u093F\u0902",
		"\u1100\u1161\u11A8",
		"\uAC00\u11A8",
		"\uAC01\u11A8",
		"👨\u200d👩\u200d👧\u200d👦a",
		"👩\u0301\u200d💻",
		"👩\u200d\u0301💻",
		"👍🏽!",
		"👍\u0301🏽",
		"🇨🇳🇯🇵",
		"🇨🇳🇯",
		"🇨🇳\u0301🇯🇵",
		"🇨🇳🇯🇵🇺🇸",
		"a\u200d👩",
		"\u0915\u094D\u0915\r\n\u0915\u094D\u0915",
	}
	for _, value := range corpus {
		assertParity(t, value)
	}
}

func TestGraphemePropertiesMatchLockedVivaAcrossUnicode(t *testing.T) {
	patterns := []func(rune) string{
		func(r rune) string { return "a" + string(r) + "\u0301b" },
		func(r rune) string { return "\u0915\u094D" + string(r) + "b" },
		func(r rune) string { return "\u0915" + string(r) + "\u0915" },
		func(r rune) string { return string(r) + "\u200D\U0001F600" },
		func(r rune) string { return "\U0001F1E6" + string(r) + "b" },
	}
	for r := rune(0); r <= 0x10FFFF; r++ {
		if r >= 0xD800 && r < 0xE000 {
			continue
		}
		for _, pattern := range patterns {
			assertParity(t, pattern(r))
		}
	}
}
