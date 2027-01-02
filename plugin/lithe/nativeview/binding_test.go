package main

import (
	"markstack/internal/editorhost/protocol"
	"strings"
	"testing"
)

func TestBoundDocumentUsesExplicitIdentity(t *testing.T) {
	for _, raw := range []string{`{}`, `{"documentID":"a","path":null}`, `{"documentID":"a","path":"../x.md"}`, `{"documentID":"a","path":"x.go"}`, `{"path":"x.md"}`} {
		p := newPanel()
		if p.bindDocument([]byte(raw)) || p.command != nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	p := newPanel()
	if !p.bindDocument([]byte(`{"documentID":"a","path":"README.md"}`)) {
		t.Fatal("binding failed")
	}
	if p.bindDocument([]byte(`{"documentID":"b","path":"README.md"}`)) {
		t.Fatal("rebound a live editor")
	}
	q, ok := p.next()
	if !ok || !q.Bound || q.Op != "read" || q.ID != "a" || q.Title != "MarkStack · README.md" || p.doc.ID != "" {
		t.Fatalf("initial %+v", q)
	}
	r := ans(1, "oops")
	r.ID = "b"
	p.complete(r)
	if p.doc.ID != "" || !p.blocked {
		t.Fatal("accepted a different file")
	}
}

func TestDocumentRefreshPreservesSelectionAndComposition(t *testing.T) {
	p := opened(t)
	p.boundID = "a"
	p.input("初稿", false, 3, 6)
	p.changed(protocol.DocumentEvent{ID: "b", Version: 2})
	if _, ok := p.next(); ok {
		t.Fatal("another document")
	}
	p.input("初pin", true, 3, 6)
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2})
	if _, ok := p.next(); ok {
		t.Fatal("read during composition")
	}
	p.input("初稿", false, 3, 6)
	q, ok := p.next()
	if !ok || q.Op != "read" || !q.Bound {
		t.Fatalf("read %+v", q)
	}
	p.complete(ans(2, "初稿"))
	if p.selected != 0 || p.start != 3 || p.end != 6 || p.draft != "初稿" {
		t.Fatal("selection lost")
	}
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2, Dirty: false})
	if _, ok := p.next(); ok || p.doc.Dirty {
		t.Fatal("save triggered another load or dirty state persisted")
	}
}

func TestDocumentRefreshNeverOverwritesNewInput(t *testing.T) {
	p := opened(t)
	p.boundID = "a"
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2})
	if _, ok := p.next(); !ok {
		t.Fatal("missing reload")
	}
	p.input("初稿新", false, 9, 9)
	p.complete(ans(2, "不同"))
	if p.draft != "初稿新" || !p.blocked {
		t.Fatal("expected retained conflict")
	}
	if _, ok := p.next(); ok {
		t.Fatal("replayed stale draft")
	}
}

func TestDocumentRefreshSkipsEchoButCatchesSubsequentEdit(t *testing.T) {
	p := opened(t)
	p.boundID = "a"
	p.input("新", false, 3, 3)
	p.next()
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2, Dirty: true})
	r := ans(2, "新")
	r.Applied = true
	p.complete(r)
	if _, ok := p.next(); ok || p.selected != 0 || p.blocked {
		t.Fatal("refreshed own write")
	}
	p.changed(protocol.DocumentEvent{ID: "a", Version: 3})
	p.next()
	p.changed(protocol.DocumentEvent{ID: "a", Version: 4})
	p.complete(ans(3, "三"))
	if q, ok := p.next(); !ok || q.Op != "read" {
		t.Fatal("lost notification during read")
	}
}

func TestInlineEditingThroughVirtualDocument(t *testing.T) {
	for _, count := range []int{13, 65, 128, 129} {
		p := canvasPanel(t, strings.Repeat("正文\n\n", count-1)+"- 列表")
		p.selectBlock(count - 1)
		if p.selected != count-1 || p.virtual() != (count > 128) || p.draft != "列表" {
			t.Fatalf("%d blocks: selected %d virtual %t", count, p.selected, p.virtual())
		}
	}
}

func TestLateEchoDoesNotConflictWithNewKeystroke(t *testing.T) {
	p := opened(t)
	p.boundID = "a"
	p.load(ans(3, "文本"))
	p.selectBlock(0)
	p.input("文本新", false, 9, 9)
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2, Dirty: true})
	q, ok := p.next()
	if !ok || q.Op != "apply" || q.Change.Text != "文本新" || p.blocked {
		t.Fatal("old notification stalled input")
	}
}

func TestNextParagraphClickIsKeptAcrossReply(t *testing.T) {
	p := canvasPanel(t, "one\n\ntwo")
	p.selectBlock(0)
	p.input("new", false, 3, 3)
	q, _ := p.next()
	p.selectBlock(1)
	r := canvasPanel(t, "new\n\ntwo").doc
	r.Version, r.Applied = 2, true
	p.complete(r)
	if p.selected != 1 || p.draft != "two" || !p.focus || q.Change.Index != 0 {
		t.Fatalf("missed second click: %d %q", p.selected, p.draft)
	}
}
func TestOldDirtyAfterSave(t *testing.T) {
	p := opened(t)
	p.boundID = "a"
	p.input("二", false, 3, 3)
	p.save()
	p.next()
	r := ans(2, "二")
	r.Applied = true
	r.Saved = true
	r.Dirty = false
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2, Dirty: true})
	p.complete(r)
	p.next()
	if p.doc.Dirty || p.code != "saved" {
		t.Errorf("old dirty notice overrode save, dirty=%v code=%q", p.doc.Dirty, p.code)
	}
}
func TestDoNotSaveNewExternalRevision(t *testing.T) {
	p := opened(t)
	p.boundID = "a"
	p.save()
	p.changed(protocol.DocumentEvent{ID: "a", Version: 2, Dirty: true})
	q, ok := p.next()
	if !ok || q.Op != "read" {
		t.Fatalf("expected refresh; got %+v", q)
	}
	p.complete(ans(2, "其它插件改了内容"))
	q, ok = p.next()
	if ok && q.Op == "save" {
		t.Errorf("prior save request silently persisted unseen revision %d", q.Version)
	}
}
