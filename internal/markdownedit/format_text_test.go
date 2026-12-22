package markdownedit

import (
	"testing"

	"markstack/internal/editing"
)

func TestFormatSourcePatchPreservesRuneBoundaries(t *testing.T) {
	const before = "\ufeff甲\r\n字🙂末"
	patch := FormatStringPatch(before, "\ufeff甲\r\n**字**🙂末")
	if before[patch.Start:patch.End] != "字" || patch.Text != "**字**" {
		t.Fatal(patch)
	}
	if got := ClearFormatText("甲 **测试** 乙"); got != "甲 测试 乙" {
		t.Fatal(got)
	}
	if got := FormatLineEnd(before, 1); got != len("\ufeff甲") {
		t.Fatal(got)
	}
}
func TestPastedWebLinkRespectsLiteralAndInvalidSourcePositions(t *testing.T) {
	const u = "https://example.com/a(b)"
	for _, at := range []int{-1, 1, 2} {
		s := editing.TextSelection(at, at)
		got, v := PastedWebLink("!", false, s, u)
		if got != s || v != u {
			t.Fatal(got, v)
		}
	}
	s := editing.TextSelection(0, 0)
	_, v := PastedWebLink("", false, s, u)
	if v != "["+u+"](https://example.com/a%28b%29)" {
		t.Fatal(v)
	}
}
