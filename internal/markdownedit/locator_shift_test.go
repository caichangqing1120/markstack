package markdownedit

import (
	"strings"
	"testing"
)

func TestShiftedLocatorUsesDocumentOffsetsForBlockAt(t *testing.T) {
	const fragment = "第一段\r\n\r\n> **第二段**\r\n"
	loc := NewLocator([]byte(fragment))
	if len(loc.Blocks) != 2 {
		t.Fatal(loc.Blocks)
	}
	expected := make([]int, len(fragment)+1)
	for pos := range expected {
		expected[pos] = loc.BlockAt(pos)
	}
	offset := 0
	for _, shift := range []int{len(strings.Repeat("前言🙂\r\n", 20)), 13, -7} {
		loc.Shift(shift)
		offset += shift
		for pos, want := range expected {
			if got := loc.BlockAt(offset + pos); got != want {
				t.Fatalf("document offset %d, fragment [%d,%d]: got block %d want %d", offset+pos, offset, offset+len(fragment), got, want)
			}
		}
		for _, pos := range []int{-1, 0, offset - 1, offset + len(fragment) + 1} {
			if got := loc.BlockAt(pos); got != -1 {
				t.Fatalf("outside offset %d mapped to %d", pos, got)
			}
		}
	}
}
