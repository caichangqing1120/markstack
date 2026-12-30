package main

import (
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

// A success mark belongs to a particular control in the same document revision.
type copyFeedback struct {
	control              gfx.ID
	documentID, position int
	source               string
	expires              time.Duration
}

func copyWithFeedback(state *model, control gfx.ID, position int, value string) bool {
	doc := state.session.Current()
	if doc == nil || !state.pendingFormatCompositionFocus().IsZero() {
		return false
	}
	if err := vivaapp.SetClipboardText(value); err != nil {
		state.message = err.Error()
		return false
	}
	state.clipboardFeedback = copyFeedback{control: control, position: position, documentID: doc.ID, source: doc.Text()}
	state.invalidator.Invalidate()
	return true
}

func wasCopied(state *model, canvas *gfx.Canvas, control gfx.ID, position int) bool {
	feedback := &state.clipboardFeedback
	if feedback.control != control || feedback.position != position {
		return false
	}
	now := canvas.Now()
	if feedback.expires == 0 {
		feedback.expires = now + 1600*time.Millisecond
	}
	doc := state.session.Current()
	if doc == nil || doc.ID != feedback.documentID || doc.Text() != feedback.source || now >= feedback.expires {
		*feedback = copyFeedback{}
		return false
	}
	canvas.RequestFrameIn(feedback.expires - now)
	return true
}

func paintCopyIcon(canvas *gfx.Canvas, palette colors, id gfx.ID, label string, bounds ui.Rect, copied bool) {
	if !copied {
		iconButton(canvas, id, icons.Copy, "", label, bounds, false, false, palette, nil)
		return
	}
	canvas.DrawIcon(icons.Check, ui.Rect{X: bounds.X + (bounds.Width-16)/2, Y: bounds.Y + (bounds.Height-16)/2, Width: 16, Height: 16}, palette.accent)
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Selected: true})
}

func copyActiveTable(state *model) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	t, doc := &state.table, state.session.Current()
	row := t.renderedIndex
	if doc == nil || !t.active || t.documentID != doc.ID || t.source != doc.Text() || row < 0 || row >= len(state.parsed.Blocks) || state.parsed.Blocks[row].Kind != markdown.Table {
		return result
	}
	value := t.copyRange()
	if t.selectionAxis == tableSelectionNone {
		value = markdownview.Plain(&state.parsed, row)
	}
	copyWithFeedback(state, tableCopyID, row, value)
	return result
}

func (t *tableEditor) copyRange() string {
	if t.selectionAxis == tableSelectionNone {
		return ""
	}
	first, last := tableSelectionRange(t, t.selectionAxis)
	return markdownedit.CopyTableAxis(t.block, t.selectionAxis == tableSelectionColumns, first, last)
}
