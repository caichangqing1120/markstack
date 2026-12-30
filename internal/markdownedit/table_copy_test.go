package markdownedit

import "testing"

func TestTableCopyAxisPreservesQuotedLineBreaks(t *testing.T) {
	src := "| A | B |\n|---|---|\n| 第一行<br>第二行 | a\"b |\n| c | d |\n"
	b := Parse([]byte(src))[0]
	if got := CopyTableAxis(b, true, 0, 0); got != "A\n\"第一行\n第二行\"\nc" {
		t.Fatalf("first column %q", got)
	}
	if got := CopyTableAxis(b, false, 1, 1); got != "\"第一行\n第二行\"\t\"a\"\"b\"" {
		t.Fatalf("row %q", got)
	}
}
