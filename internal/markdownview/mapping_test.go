package markdownview

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
)

func TestMappingDistinguishesRepeatedTextAndTableCells(t *testing.T) {
	const src = "相同\r\n\r\n相同\r\n\r\n|列|值|\r\n|---|---|\r\n|甲|二|"
	var doc markdown.Document
	Parse(&doc, src, false)
	blocks := markdownedit.Parse([]byte(src))
	mapping := Mapping(&doc, blocks)
	if len(mapping) != 3 || mapping[0] < 0 || mapping[1] <= mapping[0] || blocks[mapping[1]].Start != strings.LastIndex(src, "相同") {
		t.Fatalf("ambiguous %+v", mapping)
	}
	start, n := TableRange(&doc, 2)
	if start != 0 || n != 4 || Plain(&doc, 2) != "列\t值\n甲\t二" {
		t.Fatalf("cells: %d, %d / %q", start, n, Plain(&doc, 2))
	}
	if _, n := TableRange(&doc, -1); n != 0 {
		t.Fatal("invalid row")
	}
}
