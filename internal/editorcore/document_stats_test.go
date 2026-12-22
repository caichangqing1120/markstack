package editorcore

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStatsLocalEditAgreesWithRebuild(t *testing.T) {
	src := strings.Repeat("word 字，test\r\n", 4000)
	edited := "More" + src
	var partial, full DocumentStats
	partial.Update(src)
	if !partial.ApplyLocalLineEdit(src, edited, 0, 0, 4) {
		t.Fatal("single line fast path lost")
	}
	full.Update(edited)
	for _, i := range []int{0, 1, 4, 7, 256, utf8.RuneCountInString(edited)} {
		if a, b := partial.ByteAt(i), full.ByteAt(i); a != b || partial.LineAt(a) != full.LineAt(b) {
			t.Fatalf("offset %d: %d != %d", i, a, b)
		}
	}
}
