package markdownedit

import (
	"strings"
	"testing"
)

func TestCardCellLiteralRoundTrip(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		source := []byte(strings.ReplaceAll("<!-- keep -->\n\n| A | B |\n| --- | --- |\n| old | keep |\n\nTail\n", "\n", nl))
		for _, value := range []string{"One\nTwo|三", "**literal**", "<script>x</script>", " edge ", "a\\b & c"} {
			blocks := Parse(source)
			table := blocks[1]
			next, err := ReplaceCell(source, table, 1, 0, value)
			if err != nil {
				t.Fatalf("%q: %v", value, err)
			}
			updated := Parse(next)[1].Cells[2]
			if !updated.Editable || updated.Visible != value {
				t.Fatalf("literal lost: %+v want %q", updated, value)
			}
			if !strings.HasPrefix(string(next), string(source[:table.Cells[2].Start])) || !strings.HasSuffix(string(next), string(source[table.Cells[2].End:])) {
				t.Fatal("neighbor bytes changed")
			}
			again, err := ReplaceCell(next, Parse(next)[1], 1, 0, value+"续")
			if err != nil || Parse(again)[1].Cells[2].Visible != value+"续" {
				t.Fatalf("cannot continue: %v", err)
			}
		}
	}
}

func TestCellBoundaryWhitespaceAndBackslash(t *testing.T) {
	for _, tc := range []struct{ input, value string }{{"| A |\n| --- |\n| a b |\n", "a "}, {"| A |\n| --- |\n| a b |\n", " b"}, {"|a|b|\n|---|---|\n", "a\\"}} {
		input := []byte(tc.input)
		table := Parse(input)[0]
		row := 1
		if len(table.Cells) == 2 {
			row = 0
		}
		next, e := ReplaceCell(input, table, row, 0, tc.value)
		if e != nil {
			t.Fatalf("boundary %q: %v", tc.value, e)
		}
		if got := Parse(next)[0].Cells[row*(len(table.Cells)/(row+1))].Visible; got != tc.value {
			t.Fatalf("boundary got %q want %q", got, tc.value)
		}
	}
	for _, entity := range []string{"&copycat;", "&#12cat;", "&#x12zz;"} {
		input := []byte("| A |\n| --- |\n| " + entity + " |\n")
		if got := Parse(input)[0].Cells[1].Visible; got != entity {
			t.Fatalf("malformed entity changed: %q", got)
		}
	}
}
