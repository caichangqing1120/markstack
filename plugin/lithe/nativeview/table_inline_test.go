package main

import (
	"markstack/internal/editorhost"
	"strings"
	"testing"
)

func TestTableSwitchAfterWrite(t *testing.T) {
	const src = "before\n\n| A | B |\n|---|---|\n| first | second |\n"
	for _, change := range []string{"unchanged", "changed", "stale", "composing"} {
		t.Run(change, func(t *testing.T) {
			p := canvasPanel(t, src)
			p.selectBlock(1)
			p.chooseCell(2)
			p.input("第一个", false, 9, 9)
			q, ok := p.next()
			if !ok || q.Change.Action != "cell" || q.Change.Column != 0 || q.Change.Row != 1 {
				t.Fatal(q)
			}
			p.chooseCell(3)
			if p.cell != 2 || p.draft != "第一个" {
				t.Fatal("changed before confirmation")
			}
			e, err := (editorhost.Buffer{Source: src}).Change(*q.Change)
			if err != nil {
				t.Fatal(err)
			}
			if change == "changed" {
				e.Next = strings.Replace(e.Next, "second", "other", 1)
			}
			r := canvasPanel(t, e.Next).doc
			r.Applied = true
			r.Version = 2
			if change == "stale" {
				r.Code = "stale"
				r.Applied = false
			}
			if change == "composing" {
				p.input("pin", true, 0, 0)
			}
			p.complete(r)
			if change != "unchanged" {
				if p.cell != 2 || p.draft != "第一个" {
					t.Fatalf("changed cell: %d %q", p.cell, p.draft)
				}
				return
			}
			if p.cell != 3 || p.draft != "second" || !p.focus {
				t.Fatalf("new cell not selected: %d %q", p.cell, p.draft)
			}
			p.input("新值", false, 6, 6)
			q, ok = p.next()
			if !ok || q.Change.Row != 1 || q.Change.Column != 1 {
				t.Fatal(q)
			}
			e, err = (editorhost.Buffer{Source: e.Next}).Change(*q.Change)
			if err != nil || e.Next != "before\n\n| A | B |\n|---|---|\n| 第一个 | 新值 |\n" {
				t.Fatalf("wrong cell: %q, %v", e.Next, err)
			}
		})
	}
}

func TestInlineTableGrid(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		columns      int
	}{
		{"simple", "| A | B |\n|---|---|\n| 蓝 | 绿 |\n", 2},
		{"empty-cell", "| A | B |\n|---|---|\n| 蓝 |  |\n", 2},
		{"protected-last", "| A | B |\n|---|---|\n| 蓝 | <i>x</i> |\n", 0},
		{"padded", "| A | B |\n|---|---|\n| 蓝 |\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := canvasPanel(t, tc.source).doc.Blocks[0]
			if got := tableColumns(b); got != tc.columns {
				t.Fatalf("columns=%d want %d, cells=%+v", got, tc.columns, b.Cells)
			}
			b.Editable = false
			if tableColumns(b) != 0 {
				t.Fatal("created inputs for read-only table")
			}
		})
	}
}

// The host keys a control by its table block, row and column. Changing the
// column count must not map a different cell's undo history to that control.
func TestCellInputIdentitySurvivesTableReshape(t *testing.T) {
	p := canvasPanel(t, "| A | B |\n|---|---|\n| 1 | 2 |\n")
	cells := p.doc.Blocks[0].Cells
	tracked := p.cellField(0, cells[2])
	tracked.ready = true
	tracked.text = "1"
	next := canvasPanel(t, "| A | B | C |\n|---|---|---|\n| 1 | 2 | 3 |\n")
	other := next.doc.Blocks[0].Cells
	if p.cellField(0, other[2]).ready {
		t.Fatal("third header reused the old first body cell's history")
	}
	if p.cellField(0, other[3]) != tracked || p.cellField(1, other[3]).ready {
		t.Fatal("cell key drifted during reflow")
	}
}
