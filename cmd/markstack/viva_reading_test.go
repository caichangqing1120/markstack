package main

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestVivaFoldBadgeTracksFirstLine(t *testing.T) {
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	s.session.Current().ResetCleanContent("wrapped.md", "# "+strings.Repeat("章节标题 ", 16)+"\n\n正文\n\n# 末尾\n\n尾声")
	s.resetDocumentView()
	s.mode = readMode
	if err := d.Resize(860, 690); err != nil {
		t.Fatal(err)
	}
	if !toggleSectionFold(s, 0) {
		t.Fatal("fold failed")
	}
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	block := s.preview.blocks[0]
	heads := block.view.Headings()
	if len(heads) != 1 || heads[0].Bounds.Height <= heads[0].LineHeight {
		t.Fatalf("need a wrapped heading, got %+v", heads)
	}
	h := heads[0]
	badge, ok := findHitBounds(d, previewFoldBadges.At(0))
	want := s.previewRect.Y + previewTopInset - s.previewScroll + block.top + h.Bounds.Y + h.LineHeight/2
	if !ok || math.Abs(float64(badge.Bounds.Y+badge.Bounds.Height/2-want)) > 1 {
		t.Fatalf("badge %+v should align at %g", badge, want)
	}
	clickID(t, d, previewFoldBadges.At(0))
	if s.preview.blocks[1].folded {
		t.Fatal("badge did not expand body")
	}
}

func TestVivaPageWheelUsesReadingViewport(t *testing.T) {
	s, scroll, _ := smoothScrollFixture(t)
	e := gfx.ScrollEvent{Pages: 1, DeltaY: 2000}
	scroll(e)
	if want := e.StepYIn(1, s.previewRect.Height); s.previewScroll != want || s.viewport.Active {
		t.Fatalf("page scroll=%g want %g", s.previewScroll, want)
	}
}
