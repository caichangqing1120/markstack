package main

import (
	"strings"
	"testing"

	"markstack/internal/editorhost"
)

func canvasPanel(t *testing.T, text string) *panel {
	t.Helper()
	rows, err := (editorhost.Buffer{Source: text}).Canvas(false)
	if err != nil {
		t.Fatal(err)
	}
	p := newPanel()
	p.title = "MarkStack · README.md"
	r := ans(1, "")
	r.Blocks = rows
	r.Markdown = []byte(text)
	r.Total = len(rows)
	p.load(r)
	return p
}

func TestFindInDocument(t *testing.T) {
	p := canvasPanel(t, "😀中文\n\n"+strings.Repeat("body\n\n", 300)+"尾段 **中文**\n")
	for _, i := range []int{0, 301, 0} {
		p.find("中文")
		if p.selected != i || !p.selectHit || p.draft[p.start:p.end] != "中文" || p.styled("strong") != (i == 301) {
			t.Fatalf("%d: selected=%d text=%q %d..%d", i, p.selected, p.draft, p.start, p.end)
		}
		if _, ok := p.next(); ok {
			t.Fatal("search generated a change")
		}
	}
	p.find("missing")
	if !p.noMatch {
		t.Fatal("missing query")
	}
	p.input("draft", false, 0, 0)
	p.find("body")
	if p.selected != 0 || p.draft != "draft" {
		t.Fatal("search replaced draft")
	}
}

func TestCellSearchAndWrite(t *testing.T) {
	p := canvasPanel(t, "| A | B |\n|---|---|\n| red | blue |\n")
	p.find("blue")
	if p.selected != 0 || p.draft != "blue" {
		t.Fatal(p.selected, p.draft)
	}
	p.input("蓝色", false, 6, 6)
	q, ok := p.next()
	if !ok || !q.Canvas || q.Change.Action != "cell" || q.Change.Row != 1 || q.Change.Column != 1 {
		t.Fatal(q)
	}
	p.chooseCell(0)
	if p.draft != "蓝色" {
		t.Fatal("switched while writing")
	}
}

func TestMultiBlockAndInsertDraft(t *testing.T) {
	for _, action := range []string{"before", "after", "range"} {
		p := canvasPanel(t, "one\n\ntwo\n\nthree\n")
		p.selectBlock(0)
		p.beginInsert(action, 1)
		if action == "range" && !strings.Contains(p.draft, "one\n\ntwo") {
			t.Fatalf("range=%q", p.draft)
		}
		p.input("new", false, 3, 3)
		if _, ok := p.next(); ok {
			t.Fatal("premature write")
		}
		p.save()
		q, _ := p.next()
		if q.Change.Action != action || q.Change.Index != 0 {
			t.Fatal(q)
		}
		e, err := (editorhost.Buffer{Source: string(p.doc.Markdown)}).Change(*q.Change)
		if err != nil || !strings.HasSuffix(e.Next, "\n\nthree\n") {
			t.Fatalf("%s: %q %v", action, e.Next, err)
		}
	}
}

func TestExtendRangeKeepsEdits(t *testing.T) {
	p := canvasPanel(t, "one\n\ntwo\n\nthree\n\nfour\n")
	p.selectBlock(0)
	p.beginInsert("range", 1)
	p.input("one\n\n改", false, 0, 0)
	p.extendRange()
	if p.draft != "one\n\n改\n\nthree" || p.insert.End != 2 {
		t.Fatal(p.insert, p.draft)
	}
	p.save()
	q, _ := p.next()
	e, err := (editorhost.Buffer{Source: string(p.doc.Markdown)}).Change(*q.Change)
	if err != nil || e.Next != "one\n\n改\n\nthree\n\nfour\n" {
		t.Fatalf("%q %v", e.Next, err)
	}
}

func TestCanvasFollowSplitAtFormerPageBoundary(t *testing.T) {
	src := strings.Repeat("前文\n\n", 63) + "hello\n\nworld\n"
	p := canvasPanel(t, src)
	p.selectBlock(63)
	p.input("hello\n\n新", false, 10, 10)
	q, ok := p.next()
	if !ok || !q.Canvas || q.Change.Index != 63 {
		t.Fatal(q)
	}
	e, err := (editorhost.Buffer{Source: src}).Change(*q.Change)
	if err != nil {
		t.Fatal(err)
	}
	r := canvasPanel(t, e.Next).doc
	r.Version, r.Applied, r.Focus = 2, true, e.Focus
	p.complete(r)
	if p.selected != 64 || !p.docked || p.blocked || p.draft != "新" || p.local() {
		t.Fatalf("selected %d, draft %q, status %q", p.selected, p.draft, p.code)
	}
	p.input("新稿", false, 6, 6)
	q, ok = p.next()
	if !ok || q.Change.Index != 64 || !q.Canvas {
		t.Fatal(q)
	}
	next, err := (editorhost.Buffer{Source: e.Next}).Change(*q.Change)
	if err != nil || next.Next != strings.Replace(src, "hello", "hello\n\n新稿", 1) {
		t.Fatalf("wrong block after split: %v", err)
	}
}
