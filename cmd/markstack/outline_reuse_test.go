package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

func TestOutlinePaintingReusesOnlyCommittedPreview(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		different, composing, embedded, editMode bool
	}{
		{name: "same"},
		{name: "different-document", different: true},
		{name: "composition", composing: true},
		{name: "expanded", embedded: true},
		{name: "source-mode", editMode: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newModel()
			defer s.shutdownBackground()
			const source = "# 原文\n\n![[child]]\n\n## 结尾"
			doc := s.session.Current()
			doc.ResetCleanContent("note.md", source)
			s.mode = renderedMode
			if tc.editMode {
				s.mode = editMode
			}
			s.preview.layoutKey = previewLayoutKey{documentID: doc.ID, source: source, mode: s.mode, composing: tc.composing}
			if tc.different {
				s.preview.layoutKey.documentID++
			}
			if tc.embedded {
				s.preview.embeds = make(workspace.ExpansionMap, 1)
			}
			markdownview.Parse(&s.parsed, source, false)
			// A distinct display label makes reuse observable without timing assertions.
			spans := s.parsed.Spans(&s.parsed.Blocks[0])
			spans[0].Text = "复用"
			var canvas gfx.Canvas
			theme, palette := s.look()
			canvas.BeginFrame()
			s.paintOutline(&canvas, theme, palette, ui.Rect{Width: 260, Height: 520})
			canvas.EndFrame()
			want := "原文"
			if tc.name == "same" {
				want = "复用"
			}
			if len(s.outlines) != 2 || s.outlines[0].Title != want || s.outlines[1].Start != strings.Index(source, "## 结尾") {
				t.Fatalf("expected %q and original offsets, got %+v", want, s.outlines)
			}
		})
	}
}

func TestHTMLHeadingPaletteUsesActualSourceLines(t *testing.T) {
	s := newModel()
	defer s.shutdownBackground()
	d := s.session.NewRichHTML()
	const src = "<p>前文🙂</p>\r\n<h1>首章</h1>\r\n\r\n<p>文字</p>\r\n<h2>次章</h2>\r\n"
	d.ResetCleanContent("legacy.mh", src)
	s.html.sync(d)
	entries := s.paletteCtrl().headingEntries()
	if len(entries) != 2 {
		t.Fatalf("missing titles: %+v", entries)
	}
	for i, want := range []string{"L2", "L5"} {
		if entries[i].shortcut != want {
			t.Errorf("heading %d got %q want %q", i, entries[i].shortcut, want)
		}
		entry := s.outlines[i]
		if entry.Start <= 0 || entry.End <= entry.Start || entry.End > len(src) || !strings.Contains(src[entry.Start:entry.End], entry.Title) || entry.Rune != utf8.RuneCountInString(src[:entry.Start]) {
			t.Errorf("wrong HTML source range: %+v", entry)
		}
	}
}
