package editorhost

import (
	"strings"
	"testing"

	"markstack/internal/markdownedit"
)

func TestLongDocumentChangesPreservePrefixAndUTF16(t *testing.T) {
	prefix := "\ufeff# 标题\r\n\r\n" + strings.Repeat(strings.Repeat("中文", 65)+"\r\n\r\n", 350)
	src := prefix + "🦊**末尾**\r\n"
	b := Buffer{Source: src}
	change := Change{Index: 351, Text: "🦊替尾"}
	edit, err := b.Change(change)
	if err != nil {
		t.Fatal(err)
	}
	if edit.Next != prefix+"🦊**替尾**\r\n" || edit.Start != (Position{Line: 703, Column: 5}) || edit.End != (Position{Line: 703, Column: 6}) {
		t.Fatalf("long document patch mismatch start=%+v end=%+v text=%q", edit.Start, edit.End, edit.Text)
	}
}

func BenchmarkLongDocumentCanvas(b *testing.B) {
	for _, tc := range []struct {
		name, source string
	}{
		{"Chinese", strings.Repeat(strings.Repeat("中文", 65)+"\r\n\r\n", 350)},
		{"Styled", strings.Repeat("中英混排 **MarkStack** 正文，保留 _样式_ 和 [引用](doc.md)。\n\n", 2000)},
		{"List", strings.Repeat("- [ ] 任务甲\n- [x] 任务乙\n", 2000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			doc := Buffer{Source: tc.source}
			b.SetBytes(int64(len(doc.Source)))
			b.ReportAllocs()
			for b.Loop() {
				if rows, err := doc.Canvas(false); err != nil || len(rows) == 0 {
					b.Fatal(err, len(rows))
				}
			}
		})
	}
}

// Building the native canvas must not incur the cost of parsing all blocks
// again after computing the caret projection. Use a same-run reference so
// different Go versions and platforms can choose their own allocation counts.
func TestCanvasDoesNotParsePlainDocumentTwice(t *testing.T) {
	doc := Buffer{Source: strings.Repeat("正常中文段落\n\n", 350)}
	reference := testing.AllocsPerRun(3, func() { markdownedit.LocateInlines(doc.Source) })
	actual := testing.AllocsPerRun(3, func() {
		rows, err := doc.Canvas(false)
		if err != nil || len(rows) != 350 || rows[349].Text != "正常中文段落" {
			t.Fatalf("canvas returned %d blocks, err=%v", len(rows), err)
		}
	})
	if actual > 1.3*reference {
		t.Fatalf("canvas %.0f allocations, locator %.0f", actual, reference)
	}
}
