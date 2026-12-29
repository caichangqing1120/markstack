package main

import (
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
	"strings"
	"testing"
)

func TestPageDoesNotRepeatBlocksOrDropMarkers(t *testing.T) {
	src := "# 标题\r\n正文\r\n\r\n- [x] one\r\n- [ ] two\r\n\r\n```go\r\na\r\n```\r\n\r\n尾"
	c := client{}
	r, err := c.page(snapshot{Document: summary{Path: "note.md", ID: "d0"}, Text: &src}, protocol.Request{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"# 标题", "正文", "- [x] one", "- [ ] two", "```go\r\na\r\n```", "尾"}
	if len(r.Blocks) != len(want) {
		t.Fatalf("%+v", r)
	}
	for i, b := range r.Blocks {
		if strings.TrimRight(b.Preview, "\r\n") != want[i] {
			t.Errorf("%d: got %q expected %q", i, b.Preview, want[i])
		}
	}
}

func TestTabTokenRejectsReopenedContext(t *testing.T) {
	ctx1, _ := lithe.NewWorkspaceContext("ws", 1)
	ctx2, _ := lithe.NewWorkspaceContext("ws", 2)
	src := "same"
	s := snapshot{Document: summary{ID: "a", Version: 1, Path: "README.md"}, Text: &src}
	if (client{ctx: ctx1}).target(s) == (client{ctx: ctx2}).target(s) {
		t.Fatal("lease reused")
	}
}

func TestPageOfBlankAndLongDocument(t *testing.T) {
	for _, src := range []string{"", "\r\n", "   ", strings.Repeat("内容\n\n", 100)} {
		r, err := (client{}).page(snapshot{Document: summary{Path: "note.md", ID: "a"}, Text: &src}, protocol.Request{Page: 900})
		if err != nil || len(r.Blocks) == 0 || !r.Blocks[0].Editable || len(r.Blocks) > protocol.PageSize {
			t.Fatalf("empty or paged: %+v %v", r, err)
		}
	}
}

func TestPageKeepsTypicalDocumentOnOneContinuousPage(t *testing.T) {
	src := strings.Repeat("一段中文正文，应该在同一个连续滚动编辑页里显示。\n\n", 40)
	r, err := (client{}).page(snapshot{Document: summary{Path: "note.md", ID: "continuous"}, Text: &src}, protocol.Request{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Page != 0 || r.Total != 40 || len(r.Blocks) != 40 {
		t.Fatalf("typical document was paged: page=%d total=%d blocks=%d", r.Page, r.Total, len(r.Blocks))
	}
}

func TestProjectPresentationOnlyOutsideSourceCode(t *testing.T) {
	const image = "<img src=\"assets/example.png\" alt=\"Project diagram\" />"
	const code = "```html\n" + image + "\n```"
	text := image + "\n\n# Hello\n\n" + code + "\n\n<custom-abc foo=\"2\">keep</custom-abc>\n"
	d := snapshot{Document: summary{Path: "README.md", ID: "d1"}, Text: &text}
	before := text
	for _, op := range []string{"preview", "read"} {
		r, err := (client{}).page(d, protocol.Request{Op: op})
		if err != nil {
			t.Fatal(err)
		}
		projected := r.Source
		if op == "read" {
			for _, b := range r.Blocks {
				projected += b.Preview + "\n\n"
			}
		}
		if strings.Count(projected, "<img ") != 1 || !strings.Contains(projected, code) || strings.Count(projected, "Project diagram") != 2 || !strings.Contains(projected, "<custom-abc") || text != before {
			t.Fatalf("%s changed code, stripped unknown text or failed to present alt text: %q", op, projected)
		}
	}
}

func TestOpaqueInputNeverLosesItsOnlyView(t *testing.T) {
	sample := "<!-- raw comment -->\n\n[ref]: https://example.com\n"
	r, err := (client{}).page(snapshot{Document: summary{ID: "d1", Path: "README.md"}, Text: &sample}, protocol.Request{Op: "read"})
	if err != nil || len(r.Blocks) < 1 || r.Blocks[0].Editable {
		t.Fatal(r, err)
	}
}

func TestProjectionWindowBoundary(t *testing.T) {
	for _, count := range []int{64, 65} {
		src := strings.Repeat("正文\n\n", count-1) + "末段\n"
		doc := snapshot{Document: summary{Path: "note.md", ID: "boundary"}, Text: &src}
		for page := range 2 {
			got, err := (client{}).page(doc, protocol.Request{Page: page})
			wantPage := min(page, (count-1)/64)
			wantCount := min(64, count-wantPage*64)
			if err != nil || got.Total != count || got.Page != wantPage || len(got.Blocks) != wantCount {
				t.Fatalf("count=%d page=%d got %d blocks on page %d, error=%v", count, page, len(got.Blocks), got.Page, err)
			}
			if last := got.Blocks[wantCount-1].Text; (last == "末段") != (wantPage*64+wantCount == count) {
				t.Fatalf("unexpected last block on page %d: %q", got.Page, last)
			}
		}
	}
}

func TestWritingFollowsSplitOverPageBoundary(t *testing.T) {
	src := strings.Repeat("x\n\n", protocol.PageSize-1) + "hello\n\nworld\n"
	b := editorhost.Buffer{Source: src}
	ch := protocol.Change{Index: protocol.PageSize - 1, Text: "hello\n\nnew"}
	edit, err := b.Change(ch)
	if err != nil {
		t.Fatal(err)
	}
	if err = checkPatch(b, edit); err != nil {
		t.Fatal(err)
	}
	r, err := (client{}).page(snapshot{Text: &edit.Next, focus: edit.Focus}, protocol.Request{Op: "apply", Change: &ch})
	if err != nil || r.Page != 1 || r.Focus == nil || r.Focus.Index != protocol.PageSize || r.Blocks[0].Text != "new" || r.Blocks[1].Text != "world" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestCanvasKeepsGlobalFocus(t *testing.T) {
	src := strings.Repeat("正文\n\n", 64) + "结尾"
	f := &protocol.Focus{Index: 64, Caret: 6}
	r, err := (client{}).page(snapshot{Text: &src, focus: f}, protocol.Request{Op: "apply", Canvas: true})
	if err != nil || r.Focus != f || r.Page != 0 || string(r.Markdown) != src {
		t.Fatal("missing continuous canvas destination", err)
	}
}
