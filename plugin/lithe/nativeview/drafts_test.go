package main

import (
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestDraftAppendThenReopen(t *testing.T) {
	p := opened(t)
	p.doc.Scope = "ctx"
	p.beginAppend()
	p.input("A", false, 1, 1)
	p.save()
	q, ok := p.next()
	if !ok || q.Change.Action != "append" {
		t.Fatal("no append")
	}
	p.input("AB", false, 2, 2)
	r := ans(2, "初稿")
	r.Applied, r.Saved, r.Dirty = true, true, false
	r.Blocks = append(r.Blocks, protocol.Block{Kind: "paragraph", Editable: true, Text: "A"})
	r.Total, r.Token, r.Scope = 2, "new", "ctx"
	p.complete(r)
	var c draftCache
	c.remember(p)
	re := newPanel()
	re.title = p.title
	re.load(r)
	c.recover(re)
	if re.draft != "AB" {
		t.Fatal("lost draft")
	}
	if re.resumable && re.blocked && re.code == "recovered" {
		re.blocked, re.resumable, re.code = false, false, ""
		re.save()
		q, ok := re.next()
		if ok && q.Change != nil && q.Change.Action == "append" {
			t.Fatalf("re-appending %q after A, token=%s", q.Change.Text, q.Token)
		}
	}
}

func TestDraftConflictThenReopenTwice(t *testing.T) {
	p := opened(t)
	p.doc.Scope = "ctx"
	p.input("本地", false, 6, 6)
	p.next()
	p.complete(protocol.Reply{Code: "stale"})
	var c draftCache
	r := ans(3, "外部变更")
	r.Token, r.Scope = "external", "ctx"
	for i := 1; i <= 2; i++ {
		c.remember(p)
		p = newPanel()
		p.title = r.Title
		p.load(r)
		c.recover(p)
		if p.draft != "本地" || !p.blocked || p.resumable {
			t.Fatalf("reopening %d: draft=%q, blocked=%v, resume=%v, adding=%v", i, p.draft, p.blocked, p.resumable, p.adding)
		}
	}
}

func TestDraftUnreadableBlockThenResume(t *testing.T) {
	p := opened(t)
	p.doc.Scope = "ctx"
	p.doc.Blocks = append(p.doc.Blocks, protocol.Block{Kind: "paragraph", Editable: true, Text: "other"})
	p.doc.Total = 2
	p.input("new", false, 3, 3)
	var c draftCache
	c.remember(p)
	r := ans(1, "")
	r.Scope, r.Token, r.ReadOnly = "ctx", "token", true
	r.Blocks[0].Editable = false
	p = newPanel()
	p.title = r.Title
	p.load(r)
	c.recover(p)
	if p.resumable {
		t.Fatal("read-only resumption")
	}
	c.remember(p)
	r = ans(1, "初稿")
	r.Scope = "ctx"
	p = newPanel()
	p.title = r.Title
	p.load(r)
	c.recover(p)
	if p.resumable && p.adding {
		t.Fatal("changed update to append on read-only roundtrip")
	}
}

func TestDraftEditedDuringDiscard(t *testing.T) {
	p := opened(t)
	p.doc.Scope = "ctx"
	p.input("local", false, 5, 5)
	p.next()
	p.complete(protocol.Reply{Code: "stale"})
	p.dropping, p.discardDraft = true, p.draft
	p.command = &protocol.Request{Op: "read", Page: p.doc.Page}
	p.next()
	p.input("初稿", false, 6, 6)
	r := ans(2, "external")
	r.Scope, r.Token = "ctx", "external"
	p.complete(r)
	if p.draft != "初稿" {
		t.Fatalf("overwrote new intent after discard with %q", p.draft)
	}
}
func TestDraftConflictRevealBusy(t *testing.T) {
	p := opened(t)
	p.doc.Scope = "ctx"
	p.input("本地", false, 6, 6)
	p.next()
	p.complete(protocol.Reply{Code: "stale"})
	var c draftCache
	r := ans(3, "外部变更")
	r.Token, r.Scope = "external", "ctx"
	c.remember(p)
	p = newPanel()
	p.title = r.Title
	p.load(r)
	c.recover(p)
	p.navigate("source", 0)
	if q, ok := p.next(); !ok || q.Op != "source" {
		t.Fatal("expected source")
	}
	p.complete(protocol.Reply{Code: "busy"})
	p.input("本地的", false, 9, 9)
	p.save()
	if q, ok := p.next(); ok {
		t.Fatalf("reapplying stale draft %+v", q.Change)
	}
}
