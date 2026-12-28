package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/chromestate"
	"markstack/internal/markdownview"
)

const referenceTrackWidth = 12

var refPaneScrollID = controlTree.ID(page, "reference-scroll")

func (rp *referencePaneState) stopInput() {
	rp.glide.Stop()
	rp.grab = nil
	rp.reading.Dragging = false
}

func (rp *referencePaneState) scrollTo(y float32) gfx.EventResult {
	rp.glide.Stop()
	next := max(0, min(rp.extent, y))
	changed := next != rp.scroll
	if changed {
		rp.landing = nil
		rp.scroll = next
	}
	return gfx.EventResult{Handled: true, Repaint: changed}
}

func (rp *referencePaneState) onScroll(e gfx.ScrollEvent) gfx.EventResult {
	if !rp.open || !contains(rp.rect, ui.Point{X: e.X, Y: e.Y}) {
		return gfx.EventResult{}
	}
	if rp.extent <= 0 || rp.grab != nil {
		return gfx.EventResult{Handled: true}
	}
	if rp.glide.WheelGlides(e.Precise, e.Pages, readMode) {
		rp.glide.GlideBy(e.DeltaY, 0, rp.extent, rp.scroll, rp.preview.documentID, readMode)
		return gfx.EventResult{Handled: true, Repaint: rp.glide.Active}
	}
	return rp.scrollTo(rp.scroll + e.StepYIn(28, rp.bodyRect.Height))
}

// A conventional wheel glides independently on each side. Precise touchpad
// deltas have already been accelerated and decelerated by the platform.
func (rp *referencePaneState) advance(c *gfx.Canvas, enabled bool) {
	rp.glide.Enabled = enabled
	step := rp.glide.Step(c.Now(), c.HasClock(), c.ReduceMotion(), rp.preview.documentID, readMode, rp.scroll, 0, rp.extent, rp.target != nil || !enabled)
	if step.Apply {
		rp.scroll = step.Scroll
		rp.landing = nil
	}
	if step.RequestFrame {
		c.RequestFrame()
	}
}

// Reserve the inside edge of adjacent resize handles. Reading and scrollbar
// input share this rectangle, while the paper still fills the entire pane.
func (rp *referencePaneState) inputBounds() ui.Rect {
	r := rp.bodyRect
	if r.X > 0 {
		r.X += 4
		r.Width -= 4
	}
	if rp.layout.Leading && rp.geometry.Stacked {
		r.Height -= 4
	}
	if rp.layout.Leading && !rp.geometry.Stacked || rp.bounds.Right() < rp.windowWidth {
		r.Width -= 4
	}
	return r
}

func (rp *referencePaneState) scrollArea(c *gfx.Canvas, theme ui.Theme) components.ScrollArea {
	body := rp.inputBounds()
	return components.BeginScrollArea(c, theme, body, gfx.Size{Width: body.Width, Height: body.Height + rp.extent}).
		Bars(components.ScrollBarStyle{Size: referenceTrackWidth, Inset: 3, MinThumb: 24}).Offset(0, rp.scroll)
}

func (rp *referencePaneState) paintScrollbar(c *gfx.Canvas, theme ui.Theme, label string) {
	area := rp.scrollArea(c, theme).VerticalScrollbar(refPaneScrollID, label, "")
	rp.bar = area.EndContent()
	if rp.extent <= 0 {
		rp.grab = nil
	}
}

func (rp *referencePaneState) barPointer(e gfx.PointerEvent) gfx.EventResult {
	switch e.Kind {
	case gfx.PointerDown:
		if e.Button != gfx.PointerButtonPrimary || e.Target != refPaneScrollID || rp.extent <= 0 {
			return gfx.EventResult{}
		}
		thumb := rp.bar.VerticalThumb
		at := e.Y - thumb.Y
		if at < 0 || at >= thumb.Height {
			at = thumb.Height / 2
		}
		rp.grab = &at
	case gfx.PointerMove, gfx.PointerUp:
		if rp.grab == nil {
			return gfx.EventResult{}
		}
	case gfx.PointerExit:
		rp.grab = nil
		return gfx.EventResult{}
	default:
		return gfx.EventResult{}
	}
	result := rp.scrollTo(rp.bar.VerticalOffsetForThumb(e.Y - *rp.grab))
	if e.Kind == gfx.PointerUp {
		rp.grab = nil
	}
	return result
}

// Read from the same projection as Copy so Markdown markers and grapheme
// boundaries do not shift the visible selection.
func (rp *referencePaneState) selectSpan(at chromestate.TextPoint, clicks int) {
	end := chromestate.TextPoint{Surface: at.Surface, Offset: rp.preview.readingVisibleLength(at.Surface)}
	rp.reading.Selection.Select(chromestate.TextPoint{Surface: at.Surface}, end)
	value := rp.preview.readingSelectedText(&rp.reading, &rp.parsed)
	a, b := text.WordSpan(value, at.Offset)
	if clicks >= 3 {
		a, b = text.LineSpan(value, at.Offset)
	}
	rp.reading.Selection.Select(chromestate.TextPoint{Surface: at.Surface, Offset: a}, chromestate.TextPoint{Surface: at.Surface, Offset: b})
}

// Remember where the writer pointed, but never turn a copied selection into
// a destructive selection in the editor. Expanded and stale text is read-only.
func (rp *referencePaneState) editPoint() *chromestate.TextPoint {
	p := rp.reading.Selection.Focus
	i := p.Surface
	if rp.target != nil || rp.reading.Source == "" || rp.reading.Source != rp.Source || rp.preview.source != rp.Source || i < 0 || i >= len(rp.preview.blocks) || i >= len(rp.parsed.Blocks) || p.Offset < 0 {
		return nil
	}
	b := &rp.preview.blocks[i]
	if b.folded || b.lazyPending || b.previewBlockContent == nil || len(b.inline) != 0 || b.card.label != "" || b.image.Width > 0 || b.vector.Width > 0 {
		return nil
	}
	switch b.kind {
	case markdown.Paragraph, markdown.Heading, markdown.Item:
	default:
		return nil
	}
	caret, ok := b.view.CaretAt(p.Offset)
	if !ok || caret.Y < rp.bodyRect.Y || caret.Y >= rp.bodyRect.Bottom() || len(markdownview.Plain(&rp.parsed, i)) != b.view.TextLen() {
		return nil
	}
	return &p
}
