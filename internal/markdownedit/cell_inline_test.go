package markdownedit

import (
	"errors"
	"strings"
	"testing"
)

func mustFirstTable(t *testing.T, source []byte) Block {
	t.Helper()
	for _, b := range Parse(source) {
		if b.Kind == Table {
			return b
		}
	}
	t.Fatalf("no table block found in:\n%s", string(source))
	return Block{}
}

func TestH47PatchCellInlineFormatsAndToggleAndClear(t *testing.T) {
	base := []byte("| A | B |\n| --- | --- |\n| hello world | tail |\n")
	cases := []struct {
		name      string
		format    CellInlineFormat
		wantSub   string
		toggleOff bool
	}{
		{"bold", CellFormatBold, "| **hello** world |", true},
		{"italic", CellFormatItalic, "| *hello* world |", true},
		{"strike", CellFormatStrike, "| ~~hello~~ world |", true},
		{"code", CellFormatInlineCode, "| `hello` world |", true},
		{"highlight", CellFormatHighlight, "| ==hello== world |", true},
		{"underline", CellFormatUnderline, "| <u>hello</u> world |", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			block := mustFirstTable(t, base)
			patch, err := PatchCellInlineFormat(base, block, 1, 0, 0, len("hello"), tc.format)
			if err != nil {
				t.Fatalf("apply %s: %v", tc.name, err)
			}
			next := patch.apply(base)
			if !strings.Contains(string(next), tc.wantSub) {
				t.Fatalf("apply %s produced:\n%s\nwant substring %q", tc.name, string(next), tc.wantSub)
			}
			if !patch.Cell.Editable || patch.Cell.Visible != "hello world" {
				t.Fatalf("updated cell invalid: %+v", patch.Cell)
			}

			// Toggle off
			if tc.toggleOff {
				block2 := mustFirstTable(t, next)
				patch2, err := PatchCellInlineFormat(next, block2, 1, 0, 0, len("hello"), tc.format)
				if err != nil {
					t.Fatalf("toggle off %s: %v", tc.name, err)
				}
				reverted := patch2.apply(next)
				if string(reverted) != string(base) {
					t.Fatalf("toggle off %s produced:\n%s\nwant:\n%s", tc.name, string(reverted), string(base))
				}
			}

			// Clear format restores plain text
			block3 := mustFirstTable(t, next)
			clearPatch, err := PatchCellInlineFormat(next, block3, 1, 0, 0, len("hello"), CellFormatClear)
			if err != nil {
				t.Fatalf("clear %s: %v", tc.name, err)
			}
			cleared := clearPatch.apply(next)
			if string(cleared) != string(base) {
				t.Fatalf("clear %s produced:\n%s\nwant:\n%s", tc.name, string(cleared), string(base))
			}
		})
	}
}

func TestH47PatchCellInlineLinkEscapesPipesAndValidatesURL(t *testing.T) {
	src := []byte("| A | B |\n| --- | --- |\n| click a\\|b here | other |\n")
	block := mustFirstTable(t, src)
	cell := block.Cells[2]
	start := strings.Index(cell.Visible, "a|b")
	end := start + len("a|b")

	patch, err := PatchCellInlineLink(src, block, 1, 0, start, end, "https://example.com/path?x=1|2")
	if err != nil {
		t.Fatalf("PatchCellInlineLink failed: %v", err)
	}
	next := patch.apply(src)
	if !strings.Contains(string(next), `[a\|b](https://example.com/path?x=1\|2)`) {
		t.Fatalf("expected escaped pipes in table link, got:\n%s", string(next))
	}
	// Table structure must still have 4 cells (2x2)
	reparsed := mustFirstTable(t, next)
	if len(reparsed.Cells) != 4 {
		t.Fatalf("table structure broke: got %d cells", len(reparsed.Cells))
	}

	// Unsafe URLs must be rejected without mutating table
	for _, badURL := range []string{"javascript:alert(1)", "file:///etc/passwd", "not a url", ""} {
		if _, err := PatchCellInlineLink(src, block, 1, 0, start, end, badURL); !errors.Is(err, ErrReadOnlyBlock) {
			t.Fatalf("expected ErrReadOnlyBlock for unsafe url %q, got %v", badURL, err)
		}
	}

	// Clearing link restores text with escaped pipe intact
	clearPatch, err := PatchCellInlineFormat(next, reparsed, 1, 0, start, end, CellFormatClear)
	if err != nil {
		t.Fatalf("clear link failed: %v", err)
	}
	cleared := clearPatch.apply(next)
	if string(cleared) != string(src) {
		t.Fatalf("clear link got:\n%s\nwant:\n%s", string(cleared), string(src))
	}
}

func TestH47PatchCellInlineRejectsBreakAndAtomicFormula(t *testing.T) {
	// Cross-<br> selection must be rejected
	brSrc := []byte("| A | B |\n| --- | --- |\n| line1<br>line2 | ok |\n")
	brBlock := mustFirstTable(t, brSrc)
	brCell := brBlock.Cells[2]
	if _, err := PatchCellInlineFormat(brSrc, brBlock, 1, 0, 0, len(brCell.Visible), CellFormatBold); !errors.Is(err, ErrReadOnlyBlock) {
		t.Fatalf("expected ErrReadOnlyBlock crossing <br>, got %v", err)
	}
	if _, err := PatchCellInlineLink(brSrc, brBlock, 1, 0, 0, len(brCell.Visible), "https://example.com"); !errors.Is(err, ErrReadOnlyBlock) {
		t.Fatalf("expected ErrReadOnlyBlock link crossing <br>, got %v", err)
	}

	// Cross-atomic math formula selection must be rejected
	mathSrc := []byte("| A | B |\n| --- | --- |\n| pre $x^2$ post | ok |\n")
	mathBlock := mustFirstTable(t, mathSrc)
	mathCell := mathBlock.Cells[2]
	if _, err := PatchCellInlineFormat(mathSrc, mathBlock, 1, 0, 0, len(mathCell.Visible), CellFormatBold); !errors.Is(err, ErrReadOnlyBlock) {
		t.Fatalf("expected ErrReadOnlyBlock crossing atomic math, got %v", err)
	}
	if _, err := PatchCellInlineLink(mathSrc, mathBlock, 1, 0, 0, len(mathCell.Visible), "https://example.com"); !errors.Is(err, ErrReadOnlyBlock) {
		t.Fatalf("expected ErrReadOnlyBlock link crossing atomic math, got %v", err)
	}

	// Stale block returns ErrStaleBlock
	if _, err := PatchCellInlineFormat(append(append([]byte(nil), brSrc...), '\n'), brBlock, 1, 0, 0, 2, CellFormatBold); !errors.Is(err, ErrStaleBlock) {
		t.Fatalf("expected ErrStaleBlock, got %v", err)
	}
}
