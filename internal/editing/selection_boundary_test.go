package editing

import (
	"markstack/internal/grapheme"
	"strings"
	"testing"
)

// Compare every byte, including non-rune offsets, against a full forward walk.
// A byte-window shortcut can silently split a long emoji or a flag pair.
func TestSelectionValidationAtLongClusterBoundaries(t *testing.T) {
	for _, src := range []string{
		"中文\r\n👨‍👨‍👧‍👧e\u0301\n换行A\tB\r\n",
		"🧑" + strings.Repeat("\u0308", 80) + "\u200d🚀!",
		"标题\n" + strings.Repeat("🇨🇳", 40) + "🇦\n结束",
		strings.Repeat("अव्‍वक्", 20) + "行尾\r\n",
		"前\n" + strings.Repeat("👨‍👩‍👧", 60) + "1. 列表",
	} {
		valid := map[int]bool{0: true}
		for at := 0; at < len(src); {
			at = grapheme.Next(src, at)
			valid[at] = true
		}
		for at := 0; at <= len(src); at++ {
			for _, sel := range []Selection{TextSelection(at, at), TextSelection(at, 0), TextSelection(len(src), at)} {
				if (sel.Validate(src) == nil) != valid[at] || (sel.ValidateKnownUTF8(src) == nil) != valid[at] || (sel.ValidateKnownUTF8Bytes([]byte(src)) == nil) != valid[at] {
					t.Fatalf("boundary mismatch at %d/%d (expected %t) for %v", at, len(src), valid[at], sel)
				}
			}
		}
	}
	if TextSelection(0, 0).Validate("a\xff") == nil {
		t.Fatal("accepted invalid UTF-8 outside selection")
	}
}

func BenchmarkLongDocumentSelection(b *testing.B) {
	src := strings.Repeat("- 城市轨道交通站台 123 👩‍💻\n", 4000)
	sel := TextSelection(len(src)-1, len(src)-1)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := sel.Validate(src); err != nil {
			b.Fatal(err)
		}
	}
}
