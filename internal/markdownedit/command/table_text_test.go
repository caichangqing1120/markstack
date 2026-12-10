package command_test

import (
	"bytes"
	"strings"
	"testing"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func TestCrossCellTextReplacementPreservesRowSyntaxAndUntouchedBytes(t *testing.T) {
	for _, reversed := range []bool{false, true} {
		source := []byte("\xef\xbb\xbf# Keep\r\n\r\n| A | B | C |\r\n| :--- | ---: | :---: |\r\n| **甲乙丙** | [中间](other.md) | 尾😀字\\|后 |\r\n\r\nTail **raw** &amp;\r\n")
		table := markdownedit.Parse(source)[1]
		anchor := markdownedit.TablePoint{Row: 1, Column: 0, Offset: len("甲")}
		head := markdownedit.TablePoint{Row: 1, Column: 2, Offset: len("尾😀")}
		if reversed {
			anchor, head = head, anchor
		}
		copied, err := markdownedit.CopyTableTextRange(source, table, anchor, head)
		if err != nil || copied != "乙丙\t中间\t尾😀" {
			t.Fatalf("copy=%q err=%v", copied, err)
		}
		r := command.ReplaceTableTextRange(source, table, anchor, head, "新|文\n字", "\r\n")
		if r.Err != nil {
			t.Fatal(r.Err)
		}
		next := command.Apply(source, r.Patches)
		want := "\xef\xbb\xbf# Keep\r\n\r\n| A | B | C |\r\n| :--- | ---: | :---: |\r\n| **甲新\\|文<br>字** |  | 字\\|后 |\r\n\r\nTail **raw** &amp;\r\n"
		if string(next) != want {
			t.Fatalf("next=%q want=%q", next, want)
		}
		if len(r.Patches) != 3 {
			t.Fatalf("cross-cell transaction flattened row separators: %+v", r.Patches)
		}
		for _, p := range r.Patches {
			if bytes.ContainsAny(source[p.Start:p.End], "|\r\n") {
				t.Fatalf("patch touched table structural bytes: %+v", p)
			}
		}
		updated := markdownedit.Parse(next)[1]
		at := markdownedit.CellSourceOffset(string(next), updated.Cells[3], len("甲新|文\n字"))
		if r.Sel.Anchor != at || r.Sel.Head != at {
			t.Fatalf("caret=%+v want=%d", r.Sel, at)
		}
	}
}

func TestCrossCellTextRejectsUnknownStaleAndAtomicInteriorBeforeAnyPatch(t *testing.T) {
	for _, middle := range []string{"<unknown>opaque</unknown>", "$x^2$", "![示意图](p.png)"} {
		source := []byte("| A | B | C |\n| --- | --- | --- |\n| left | " + middle + " | right |\n")
		table := markdownedit.Parse(source)[0]
		if strings.HasPrefix(middle, "<") {
			r := command.ReplaceTableTextRange(source, table, markdownedit.TablePoint{Row: 1, Column: 0, Offset: 2}, markdownedit.TablePoint{Row: 1, Column: 2, Offset: 3}, "X", "\n")
			if r.Err == nil || len(r.Patches) != 0 {
				t.Fatalf("unknown middle cell partially edited: %+v", r)
			}
			continue
		}
		cell := table.Cells[4]
		r := command.ReplaceTableTextRange(source, table, markdownedit.TablePoint{Row: 1, Column: 1}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: len(cell.Visible)}, "X", "\n")
		if r.Err != nil || !strings.Contains(string(command.Apply(source, r.Patches)), "| left | X | right |") {
			t.Fatalf("complete atomic replacement rejected: %+v", r)
		}
		r = command.ReplaceTableTextRange(source, table, markdownedit.TablePoint{Row: 1, Column: 1, Offset: 1}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: len(cell.Visible)}, "X", "\n")
		if r.Err == nil || len(r.Patches) != 0 {
			t.Fatalf("atomic interior editable: %+v", r)
		}
		copied, err := markdownedit.CopyTableTextRange(source, table, markdownedit.TablePoint{Row: 1, Column: 1}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: len(cell.Visible)})
		if err != nil || copied != middle {
			t.Fatalf("atomic copy=%q err=%v", copied, err)
		}
		stale := append(bytes.Clone(source), '\n')
		r = command.ReplaceTableTextRange(stale, table, markdownedit.TablePoint{Row: 1, Column: 0}, markdownedit.TablePoint{Row: 1, Column: 0, Offset: 1}, "X", "\n")
		if r.Err == nil || len(r.Patches) != 0 {
			t.Fatalf("stale table edited: %+v", r)
		}
	}
}

func TestCrossCellTextCopyAcrossHeaderAndRowsKeepsTabsAndCellNewlines(t *testing.T) {
	source := []byte("| 甲乙 | B |\n| --- | --- |\n| one<br>two | 😀末 |\n")
	table := markdownedit.Parse(source)[0]
	got, err := markdownedit.CopyTableTextRange(source, table, markdownedit.TablePoint{Row: 0, Column: 0, Offset: len("甲")}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: len("😀")})
	if err != nil || got != "乙\tB\none\ntwo\t😀" {
		t.Fatalf("copy=%q err=%v", got, err)
	}
	for _, point := range []markdownedit.TablePoint{{Row: 1, Column: 1, Offset: 1}, {Row: -1}, {Row: 1, Column: 2}} {
		if r := command.ReplaceTableTextRange(source, table, point, markdownedit.TablePoint{Row: 1, Column: 1}, "X", "\n"); r.Err == nil || len(r.Patches) != 0 {
			t.Fatalf("invalid point edited: %+v %+v", point, r)
		}
	}
}
