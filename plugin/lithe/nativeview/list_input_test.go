package main

import (
	"testing"

	"markstack/internal/editorhost"
)

func TestFollowListWhileWriting(t *testing.T) {
	for _, tc := range []struct {
		submitted, typed, row, want string
		cursor, caret               int
	}{
		{"a\nbc", "a\n中😀bc", "中😀bc", "- a\n- 中😀bc", len("a\n中😀"), len("中😀")},
		{"a\nbc", "a\nb中c", "b中c", "- a\n- b中c", len("a\nb中"), len("b中")},
		{"abc\n", "abc\n继续\n末", "继续\n末", "- abc\n- 继续\n- 末", len("abc\n继续\n末"), len("继续\n末")},
		{"a\nbc", "a\nc", "c", "- a\n- c", len("a\n"), 0},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			const src = "- abc"
			p := canvasPanel(t, src)
			p.selectBlock(0)
			at := len(tc.submitted)
			if tc.submitted == "a\nbc" {
				at = len("a\n")
			}
			p.input(tc.submitted, false, at, at)
			q, ok := p.next()
			if !ok || q.Change == nil {
				t.Fatal("missing split")
			}
			e, err := (editorhost.Buffer{Source: src}).Change(*q.Change)
			if err != nil || e.Focus == nil {
				t.Fatal(e, err)
			}
			p.input(tc.typed, false, tc.cursor, tc.cursor)
			p.save()
			r := canvasPanel(t, e.Next).doc
			r.Version, r.Applied, r.Focus = 2, true, e.Focus
			p.complete(r)
			if p.blocked || p.selected != 1 || p.start != tc.caret || p.end != p.start || p.draft != tc.row {
				t.Fatalf("selected=%d, cursor=%d..%d, text=%q, status=%q", p.selected, p.start, p.end, p.draft, p.code)
			}
			next, ok := p.next()
			if !ok || next.Change == nil || next.Op != "save" || next.Version != 2 || next.Change.Index != 1 || next.Change.Text != tc.row {
				t.Fatal(next)
			}
			final, err := (editorhost.Buffer{Source: e.Next}).Change(*next.Change)
			if err != nil || final.Next != tc.want {
				t.Fatalf("got %q, err %v, want %q", final.Next, err, tc.want)
			}
		})
	}
}

func TestFollowListProtectsEditsBeforeSplit(t *testing.T) {
	const src = "- abc"
	p := canvasPanel(t, src)
	p.selectBlock(0)
	p.input("a\nbc", false, 2, 2)
	q, _ := p.next()
	e, err := (editorhost.Buffer{Source: src}).Change(*q.Change)
	if err != nil {
		t.Fatal(err)
	}
	p.input("新a\nbc", false, 3, 3)
	r := canvasPanel(t, e.Next).doc
	r.Version, r.Applied, r.Focus = 2, true, e.Focus
	p.complete(r)
	if _, ok := p.next(); ok || !p.blocked || p.draft != "新a\nbc" {
		t.Fatalf("ambiguous draft was replayed or dropped: %+v", p)
	}
}

func TestEditingListPreservesVisibleMarker(t *testing.T) {
	for _, tc := range []struct{ src, marker string }{
		{"- 1123", "•"}, {"+ 中文", "•"}, {"* 中文", "•"}, {"9) 中文", "9)"}, {"10. 中文", "10."}, {"- [x] 任务", "☑"}, {"- [ ] 任务", "☐"}, {"普通段落", ""},
	} {
		p := canvasPanel(t, tc.src)
		b := p.doc.Blocks[0]
		if got := editingMarker(b); got != tc.marker {
			t.Errorf("%s has marker %q, want %q", tc.src, got, tc.marker)
		}
	}
}
