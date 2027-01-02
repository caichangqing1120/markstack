package main

import (
	"markstack/internal/editorhost/protocol"
	"testing"
)

func TestParagraphDragGuards(t *testing.T) {
	p := canvasPanel(t, "中文正文\n\n下一段落\n\n保留")
	if !p.beginSelection(1, 6, 0, 6) || p.span.original != "中文正文\n\n下一段落" || p.start != 6 || p.end != 20 {
		t.Fatalf("reverse selection: %+v", p.span)
	}
	if p.local() {
		t.Fatal("selecting changed text")
	}
	p.input("中文xin段落", true, 9, 9)
	if _, ok := p.next(); ok {
		t.Fatal("sent composition")
	}
	p.input("中文新段落", false, 9, 9)
	q, ok := p.next()
	if !ok || q.Change == nil || q.Change.Text != "新" || q.Change.Action != "selection" || q.Change.End != 6 || q.Change.Last != 1 {
		t.Fatalf("request %+v", q)
	}
	p.input("中文新的一段落", false, 15, 15)
	r := canvasPanel(t, "中文新段落\n\n保留").doc
	r.Applied = true
	r.Focus = &protocol.Focus{Index: 0, Caret: 9}
	p.complete(r)
	if p.span != nil || p.draft != "中文新的一段落" || p.blocked {
		t.Fatal("lost continued typing", p.draft, p.code)
	}
	if q, ok = p.next(); !ok || q.Change == nil || q.Change.Action != "" || q.Change.Text != p.draft {
		t.Fatalf("follow-up %+v", q)
	}
}
func TestDragAcrossProtectedRows(t *testing.T) {
	for _, src := range []string{"one\n\n# ![alt](a.jpg)\n\nthree", "one\n\n![alt](a.jpg)\n\nthree", "one\n\n- $x$\n\nthree", "one\n\n---\n\nthree"} {
		p := canvasPanel(t, src)
		if p.beginSelection(0, 1, 2, 1) {
			t.Fatal("unsafe selection", src)
		}
	}
}

func TestSelectionPendingDraft(t *testing.T) {
	const original = "中文正文\n\n下一段落"
	p := canvasPanel(t, original)
	p.doc.Scope = "scope"
	if !p.beginSelection(0, 6, 1, 6) {
		t.Fatal("selection")
	}
	p.input("中文xin段落", true, 6, 9)
	if _, _, ok := p.highlight(0); ok {
		t.Error("stale selection covers preedit")
	}
	p.input("中文新段落", false, 9, 9)
	p.save()
	if q, ok := p.next(); !ok || q.Op != "save" || q.Change.Text != "新" {
		t.Fatal(q)
	}
	p.save()
	if p.saveNext {
		t.Error("duplicate save of a merged draft")
	}
	p.input(original, false, 6, 20)
	p.save()
	if !p.saveNext {
		t.Error("missing save after undo")
	}
	var cache draftCache
	cache.remember(p)
	resumed := canvasPanel(t, "中文新段落")
	resumed.doc.Scope = p.doc.Scope
	cache.recover(resumed)
	if resumed.draft != original || !resumed.blocked || !resumed.copyOnly {
		t.Errorf("missing unsynced undo on reopen: %q", resumed.draft)
	}
}

func TestDragAcrossStructuredBlocks(t *testing.T) {
	for _, tc := range []struct {
		src, copied string
		last        int
	}{
		{"# 中文标题\n\n下文段落", "标题\n\n下文", 1},
		{"- 中文列表\n- 下文条目", "列表\n下文", 1},
		{"中文正文\n\n# 中间标题\n\n- 下文条目", "正文\n\n中间标题\n\n下文", 2},
		{"> 中文引用\n\n下文段落", "引用\n\n下文", 1},
	} {
		p := canvasPanel(t, tc.src)
		if !p.beginSelection(tc.last, 6, 0, 6) {
			t.Errorf("rejected %q", tc.src)
			continue
		}
		if got := p.draft[p.start:p.end]; got != tc.copied {
			t.Errorf("copied %q want %q", got, tc.copied)
		}
	}
}
