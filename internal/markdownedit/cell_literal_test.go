package markdownedit

import "testing"

func TestCellTextLiteralCodecNeverCreatesMathOrEmojiObjects(t *testing.T) {
	for _, value := range []string{"(plain)", "[label](p.md)", ":smile:", "==highlight==", "$x$", "x^2^"} {
		source := []byte("| A |\n| --- |\n| " + CellText(value) + " |\n")
		block := Parse(source)[0]
		cell := block.Cells[1]
		if !cell.Editable || cell.Visible != value {
			t.Errorf("literal %q is not editable text: source=%q cell=%+v", value, source, cell)
			continue
		}
		for offset := range len(cell.Visible) + 1 {
			if _, _, atomic := CellAtomicTextRange(cell, offset, false); atomic {
				t.Fatalf("literal %q became an atomic formula/image: source=%q", value, source)
			}
		}
	}
}
