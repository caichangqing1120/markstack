package editorhost

import (
	"markstack/internal/markdownedit"
	"testing"
)

func TestImageTextProjection(t *testing.T) {
	for _, tc := range []struct{ source, visible, typed, want string }{
		{"前 ![图](pic.png) 后\n", "前 图 后", "前 图 改", "前 ![图](pic.png) 改\n"},
		{"前 ![图](pic.png) 后\n", "前 图 后", "换 图 后", "换 ![图](pic.png) 后\n"},
		{"**前** ![图](pic.png) 后\n", "前 图 后", "换 图 后", "**换** ![图](pic.png) 后\n"},
		{"前 ![图](pic.png) 后\n", "前 图 后", "前 照片 后", "前 ![照片](pic.png) 后\n"},
		{"\ufeff![图](pic(1).png \"图注\")\r\n", "图", "新图", "\ufeff![新图](pic(1).png \"图注\")\r\n"},
		{"![](pic.png)\n", "", "描述", "![描述](pic.png)\n"},
		{"![甲](a.png) ![乙](b.png)\n", "甲 乙", "甲 新", "![甲](a.png) ![新](b.png)\n"},
		{"前 ![图](pic.png) 后\n**粗体**\r\n", "前 图 后\n粗体", "前 图 后\n换", "前 ![图](pic.png) 后\n**换**\r\n"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			b := Buffer{Source: tc.source}
			rows, err := b.Canvas(false)
			if err != nil || len(rows) != 1 || !rows[0].Editable || !rows[0].Image || rows[0].Text != tc.visible {
				l, sp := markdownedit.LocateInlines(tc.source)
				t.Fatalf("got %#v err %v loc=%+v spans=%+v", rows, err, l.Blocks, sp)
			}
			e, err := b.Change(Change{Text: tc.typed})
			if err != nil || e.Next != tc.want || b.Source[:e.From]+e.Text+b.Source[e.To:] != tc.want {
				t.Fatalf("got %q err %v want %q", e.Next, err, tc.want)
			}
		})
	}
}

func TestImageCaptionKeepsReferences(t *testing.T) {
	b := Buffer{Source: "前 ![旧][a] 后\n\n[a]: pic.png\n"}
	rows, err := b.Canvas(false)
	if err != nil || !rows[0].Editable || rows[0].Text != "前 旧 后" {
		t.Fatalf("%+v %v", rows, err)
	}
	e, err := b.Change(Change{Text: "前 新 后"})
	if err != nil || e.Next != "前 ![新][a] 后\n\n[a]: pic.png\n" {
		t.Fatalf("result %q err %+v", e.Next, err)
	}
}

func TestImageCaptionRejectsUnsafe(t *testing.T) {
	for _, tc := range []struct{ src, typed string }{
		{"前 ![旧](a.png) 后", "换"},
		{"前 ![旧](a.png) 后", "前 ![旧](b.png) 后"},
		{"前 ![旧](a.png) 后", "前 新](b.png) 后"},
		{"![旧][a] [链接](doc.md)\n\n[a]:pic.png\n", "新"},
		{"![甲][]\n\n[甲]: first.png\n[乙]: second.png\n", "乙"},
		{"![甲]\n\n[甲]: first.png\n[乙]: second.png\n", "乙"},
	} {
		e, err := (Buffer{Source: tc.src}).Change(Change{Text: tc.typed})
		if err == nil {
			t.Errorf("unsafe change %q => %q", tc.src, e.Next)
		}
	}
}

func TestImageCaptionContinueOnNextLine(t *testing.T) {
	for _, tc := range []struct {
		src, typed, want string
		trailing         int
	}{
		{"![图](a.png)\n", "图\n", "![图](a.png)\n\n", 0},
		{"![图](a.png)\n\n", "图\n内容", "![图](a.png)\n内容\n", 1},
		{"![图](a.png)\n", "图\n内容", "![图](a.png)\n内容\n", 0},
		{"![图](a.png)\r\n", "图\n\n内容", "![图](a.png)\r\n\r\n内容\r\n", 0},
		{"![](a.png)\n", "\n", "![](a.png)\n\n", 0},
	} {
		e, err := (Buffer{Source: tc.src}).Change(Change{Text: tc.typed, Trailing: tc.trailing, Start: len(tc.typed), End: len(tc.typed)})
		if err != nil || e.Next != tc.want || e.Focus == nil {
			t.Errorf("got %q, focus %+v, err %v want %q", e.Next, e.Focus, err, tc.want)
			continue
		}
		rows, err := (Buffer{Source: e.Next}).Canvas(false)
		active := rows[e.Focus.Index].Text
		if err != nil || len(active)+e.Focus.Trailing != e.Focus.Caret {
			t.Errorf("caret out of sync %q, focus %+v, active %q, err %v", tc.src, e.Focus, active, err)
		}
	}
}

func TestImageParagraphSpacesAndFastReturn(t *testing.T) {
	for _, tc := range []struct{ src, visible, typed, want string }{
		{"前 ![图](a.png) 后\n", "前 图 后", "前 图 后 ", "前 ![图](a.png) 后 \n"},
		{"前 ![图](a.png) 后  \n", "前 图 后  ", "前 图 后  新", "前 ![图](a.png) 后  新\n"},
		{"前 ![图](a.png) 后  \n", "前 图 后  ", "前 图 后 ", "前 ![图](a.png) 后 \n"},
		{"前 ![图](a.png) 后\n", "前 图 后", "前 图 后新\n", "前 ![图](a.png) 后新\n\n"},
		{"![图](a.png)\r\n", "图", "图新\n内容", "![图新](a.png)\r\n内容\r\n"},
		{"![](a.png)\r\n", "", "新\n内容", "![新](a.png)\r\n内容\r\n"},
	} {
		b := Buffer{Source: tc.src}
		rows, err := b.Canvas(false)
		if err != nil || len(rows) != 1 || rows[0].Text != tc.visible {
			t.Errorf("src %q, visible %+v, err %v", tc.src, rows, err)
			continue
		}
		e, err := b.Change(Change{Text: tc.typed, Start: len(tc.typed), End: len(tc.typed)})
		if err != nil || e.Next != tc.want || b.Source[:e.From]+e.Text+b.Source[e.To:] != tc.want {
			t.Errorf("typed %q got %q err %v want %q", tc.typed, e.Next, err, tc.want)
		}
	}
}
