package main

import (
	"strings"
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestUnchangedCanvas(t *testing.T) {
	p := canvasPanel(t, "# 开篇\n\n正文 **粗体**")
	p.doc.Scope = "test"
	p.doc.ID = "1"
	base := p.doc
	base.Blocks = nil
	base.Markdown = append([]byte(nil), p.doc.Markdown...)
	base.Version++
	base.Dirty = false
	base.Saved = true
	for _, tc := range []struct {
		name   string
		change func(*protocol.Reply)
		reuse  bool
	}{
		{"same", func(*protocol.Reply) {}, true},
		{"contents", func(r *protocol.Reply) { r.Markdown = []byte("# 新题") }, false},
		{"workspace", func(r *protocol.Reply) { r.Scope = "other" }, false},
		{"file", func(r *protocol.Reply) { r.ID = "2" }, false},
		{"permissions", func(r *protocol.Reply) { r.ReadOnly = true }, false},
		{"trailing", func(r *protocol.Reply) { r.Focus = &protocol.Focus{Index: 1, Trailing: 1} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.change(&r)
			p.projectReply(&r)
			if r.Code != "" || len(r.Blocks) == 0 || (&p.doc.Blocks[0] == &r.Blocks[0]) != tc.reuse || !r.Saved || r.Version != base.Version {
				t.Fatalf("invalid projection %v", r)
			}
			if r.ReadOnly && r.Blocks[0].Editable {
				t.Fatal("stale permissions")
			}
			if tc.name == "contents" && r.Blocks[0].Text != "新题" {
				t.Fatal("stale heading")
			}
		})
	}
	p.doc.Focus = &protocol.Focus{Index: 1, Trailing: 1}
	p.doc.Blocks[1].Text += "\n"
	p.projectReply(&base)
	if base.Blocks[1].Text != "正文 粗体" {
		t.Fatalf("reused transient editor state: %q", base.Blocks[1].Text)
	}
}

func BenchmarkProjectReply(b *testing.B) {
	src := []byte(strings.Repeat("把每次出发的时间、地点和**补能选择**记在这里。\n\n", 2100))
	p := newPanel()
	p.doc.ID, p.doc.Scope, p.doc.Markdown = "d", "workspace", src
	p.projectReply(&p.doc)
	for _, kind := range []string{"parse", "unchanged"} {
		b.Run(kind, func(b *testing.B) {
			reply := p.doc
			reply.Markdown = append([]byte(nil), src...)
			if kind == "parse" {
				reply.ID = "different"
			}
			b.ReportAllocs()
			for b.Loop() {
				p.projectReply(&reply)
			}
			if len(reply.Blocks) != 2100 {
				b.Fatalf("%d blocks", len(reply.Blocks))
			}
		})
	}
}
