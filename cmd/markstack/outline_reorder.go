package main

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	outlineRowHeightPx     = 28
	outlineDragThresholdPx = 6
	outlineAutoScrollZone  = 24
)

type outlineDrag struct {
	documentID int
	source     string
	pointer    int32
	fromIdx    int
	origin     ui.Point
	current    ui.Point
	active     bool
	targetIdx  int
	placement  markdownedit.OutlineDropPlacement
	valid      bool
	indicator  ui.Rect
	autoScroll float32
}

// outlineSectionRange returns the byte interval [start, end) covering heading
// entry index and its subordinate body up to (but not including) the next
// heading with level <= entries[index].Level, or EOF.
func outlineSectionRange(source string, entries []outlineEntry, index int) (int, int) {
	if index < 0 || index >= len(entries) || len(source) == 0 {
		return 0, 0
	}
	headings := make([]markdownedit.OutlineHeading, len(entries))
	for i, e := range entries {
		headings[i] = markdownedit.OutlineHeading{Start: e.start, Level: e.Level}
	}
	return markdownedit.OutlineSectionRange(source, headings, index)
}

func siblingSectionNeighbor(entries []outlineEntry, index, delta int) (int, bool) {
	if index < 0 || index >= len(entries) {
		return -1, false
	}
	targetLevel := entries[index].Level
	if delta < 0 {
		for i := index - 1; i >= 0; i-- {
			if entries[i].Level < targetLevel {
				return -1, false
			}
			if entries[i].Level == targetLevel {
				return i, true
			}
		}
		return -1, false
	}
	for i := index + 1; i < len(entries); i++ {
		if entries[i].Level < targetLevel {
			return -1, false
		}
		if entries[i].Level == targetLevel {
			return i, true
		}
	}
	return -1, false
}

func (panel *outlinePanel) headings() []markdownedit.OutlineHeading {
	headings := make([]markdownedit.OutlineHeading, len(panel.entries))
	for i, e := range panel.entries {
		end := 0
		if i < len(panel.headingEnds) {
			end = panel.headingEnds[i]
		}
		headings[i] = markdownedit.OutlineHeading{Start: e.start, End: end, Level: e.Level}
	}
	return headings
}

func (panel *outlinePanel) isFiltered() bool {
	if panel.query != "" {
		return true
	}
	if panel.filter != nil && panel.filter.String() != "" {
		for _, r := range panel.filter.String() {
			if r != ' ' && r != '\t' && r != '\r' && r != '\n' {
				return true
			}
		}
	}
	return false
}

func (panel *outlinePanel) canDragReorder(state *model) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false
	}
	if panel.recent || panel.isFiltered() || len(panel.entries) == 0 || panel.documentID != current.ID {
		return false
	}
	if hasBlockingOverlay(state) || state.documentComposing(current) || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	return true
}

func (panel *outlinePanel) cancelDrag(suppressClick bool) bool {
	if panel.drag == nil {
		return false
	}
	wasActive := panel.drag.active
	panel.drag = nil
	if wasActive && suppressClick {
		panel.suppressClick = true
	}
	return wasActive
}

func (panel *outlinePanel) onDragPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		panel.drag = nil
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		idx, ok := event.Target.In(outlineRows)
		if !ok || idx < 0 || idx >= len(panel.entries) || !panel.canDragReorder(state) {
			return gfx.EventResult{}
		}
		current := state.session.Current()
		panel.drag = &outlineDrag{
			documentID: current.ID,
			source:     current.Editor.CommittedString(),
			pointer:    event.PointerID,
			fromIdx:    idx,
			origin:     ui.Point{X: event.X, Y: event.Y},
			current:    ui.Point{X: event.X, Y: event.Y},
			targetIdx:  -1,
		}
		// Leave Handled=false until |ΔY| >= 6px so <6px preserves 350ms peek and single-click jump.
		return gfx.EventResult{}

	case gfx.PointerMove:
		drag := panel.drag
		if drag == nil {
			return gfx.EventResult{}
		}
		if drag.pointer != event.PointerID {
			return gfx.EventResult{Handled: drag.active}
		}
		current := state.session.Current()
		if !panel.canDragReorder(state) || current == nil || drag.documentID != current.ID || drag.source != current.Editor.CommittedString() {
			wasActive := panel.cancelDrag(true)
			return gfx.EventResult{Handled: wasActive, Repaint: wasActive}
		}
		dy := event.Y - drag.origin.Y
		if dy < 0 {
			dy = -dy
		}
		if !drag.active {
			if dy < outlineDragThresholdPx {
				return gfx.EventResult{}
			}
			if !state.flushCardDraft() {
				panel.drag = nil
				return gfx.EventResult{}
			}
			committed := current.Editor.CommittedString()
			panel.index(current.ID, committed)
			state.outlines = panel.entries
			if drag.fromIdx < 0 || drag.fromIdx >= len(panel.entries) {
				panel.drag = nil
				return gfx.EventResult{}
			}
			drag.source = committed
			drag.active = true
			// Cancel any active or pending section peek once drag engages.
			panel.peek = sectionPreview{blocked: outlineRows.At(drag.fromIdx)}
		}
		drag.current = ui.Point{X: event.X, Y: event.Y}
		drag.updateTarget(panel, current.Newline(), drag.current)
		return gfx.EventResult{Handled: true, Repaint: true}

	case gfx.PointerUp:
		drag := panel.drag
		if drag == nil {
			return gfx.EventResult{}
		}
		if drag.pointer != event.PointerID {
			return gfx.EventResult{Handled: drag.active}
		}
		panel.drag = nil
		if !drag.active {
			// Movement stayed under 6px: let normal click/long-press release proceed.
			return gfx.EventResult{}
		}
		panel.suppressClick = true
		panel.peek = sectionPreview{blocked: outlineRows.At(drag.fromIdx)}
		if event.Button == gfx.PointerButtonPrimary && panel.canDragReorder(state) {
			current := state.session.Current()
			if current != nil && drag.documentID == current.ID && drag.source == current.Editor.CommittedString() {
				drag.current = ui.Point{X: event.X, Y: event.Y}
				drag.updateTarget(panel, current.Newline(), drag.current)
				if drag.valid {
					panel.moveSection(state, drag.fromIdx, drag.targetIdx, drag.placement)
				}
			}
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: state}).activeEditorFocus()}

	case gfx.PointerExit:
		if panel.drag != nil {
			wasActive := panel.cancelDrag(true)
			return gfx.EventResult{Handled: wasActive, Repaint: wasActive}
		}
	}
	return gfx.EventResult{}
}

func (drag *outlineDrag) updateTarget(panel *outlinePanel, newline string, pt ui.Point) {
	drag.valid = false
	drag.targetIdx = -1
	drag.indicator = ui.Rect{}
	drag.autoScroll = 0

	rowsRect := panel.rowsRect
	if len(panel.rows) == 0 || rowsRect.Width <= 0 || rowsRect.Height <= 0 {
		return
	}
	if pt.X < rowsRect.X-24 || pt.X > rowsRect.Right()+24 || pt.Y < rowsRect.Y-16 || pt.Y > rowsRect.Bottom()+16 {
		return
	}

	maxScroll := max(float32(0), float32(len(panel.rows)*outlineRowHeightPx)-rowsRect.Height)
	if pt.Y >= rowsRect.Y && pt.Y < rowsRect.Y+outlineAutoScrollZone && panel.scroll > 0 {
		ratio := (rowsRect.Y + outlineAutoScrollZone - pt.Y) / outlineAutoScrollZone
		drag.autoScroll = -(2 + 8*ratio)
	} else if pt.Y > rowsRect.Bottom()-outlineAutoScrollZone && pt.Y <= rowsRect.Bottom() && panel.scroll < maxScroll {
		ratio := (pt.Y - (rowsRect.Bottom() - outlineAutoScrollZone)) / outlineAutoScrollZone
		drag.autoScroll = 2 + 8*ratio
	}

	relY := pt.Y - rowsRect.Y + panel.scroll
	var visRow int
	var frac float32
	totalH := float32(len(panel.rows) * outlineRowHeightPx)
	switch {
	case relY < 0:
		visRow = 0
		frac = 0
	case relY >= totalH:
		visRow = len(panel.rows) - 1
		frac = 1
	default:
		visRow = int(relY / outlineRowHeightPx)
		frac = (relY - float32(visRow*outlineRowHeightPx)) / outlineRowHeightPx
	}
	if visRow < 0 || visRow >= len(panel.rows) {
		return
	}
	targetIdx := panel.rows[visRow]
	var placement markdownedit.OutlineDropPlacement
	switch {
	case frac < 0.30:
		placement = markdownedit.DropBefore
	case frac <= 0.70:
		placement = markdownedit.DropInto
	default:
		placement = markdownedit.DropAfter
	}

	if _, ok := markdownedit.PlanOutlineMove(drag.source, newline, panel.headings(), drag.fromIdx, targetIdx, placement); !ok {
		return
	}

	rowY := rowsRect.Y + float32(visRow*outlineRowHeightPx) - panel.scroll
	var indicator ui.Rect
	switch placement {
	case markdownedit.DropBefore:
		indicator = ui.Rect{X: rowsRect.X + 4, Y: rowY - 1, Width: max(0, rowsRect.Width-8), Height: 2}
	case markdownedit.DropAfter:
		indicator = ui.Rect{X: rowsRect.X + 4, Y: rowY + outlineRowHeightPx - 2, Width: max(0, rowsRect.Width-8), Height: 2}
	case markdownedit.DropInto:
		indicator = ui.Rect{X: rowsRect.X + 2, Y: rowY + 1, Width: max(0, rowsRect.Width-4), Height: outlineRowHeightPx - 3}
	}

	drag.targetIdx = targetIdx
	drag.placement = placement
	drag.indicator = indicator
	drag.valid = true
}

func (panel *outlinePanel) paintDragOverlay(state *model, canvas *gfx.Canvas, palette colors) {
	drag := panel.drag
	if drag == nil || !drag.active {
		return
	}
	current := state.session.Current()
	if !panel.canDragReorder(state) || current == nil || drag.documentID != current.ID || drag.source != current.Editor.CommittedString() {
		panel.drag = nil
		return
	}
	if drag.autoScroll != 0 {
		maxScroll := max(float32(0), float32(len(panel.rows)*outlineRowHeightPx)-panel.rowsRect.Height)
		nextScroll := max(float32(0), min(panel.scroll+drag.autoScroll, maxScroll))
		if nextScroll != panel.scroll {
			panel.scroll = nextScroll
			drag.updateTarget(panel, current.Newline(), drag.current)
			canvas.RequestFrameIn(16 * time.Millisecond)
		}
	}
	if !drag.valid {
		return
	}
	if drag.placement == markdownedit.DropInto {
		canvas.RoundedBorder(drag.indicator, radiusSM, 2, palette.accent, palette.accent.WithAlpha(0.10))
		return
	}
	canvas.Rounded(drag.indicator, 1, palette.accent)
	dot := ui.Rect{X: drag.indicator.X - 2, Y: drag.indicator.Y - 2, Width: 6, Height: 6}
	canvas.Rounded(dot, 3, palette.accent)
}

// moveOutlineSection swaps heading section `index` with its adjacent sibling
// section (`delta == -1` up, `delta == 1` down) using Document.ApplyPatches
// so newlines, BOM, and single-step Undo remain intact.
func (state *model) moveOutlineSection(index, delta int) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false
	}
	panel := &state.outlinePanel
	panel.index(current.ID, current.Editor.CommittedString())
	state.outlines = panel.entries
	neighbor, ok := siblingSectionNeighbor(panel.entries, index, delta)
	if !ok {
		return false
	}
	placement := markdownedit.DropAfter
	if delta < 0 {
		placement = markdownedit.DropBefore
	}
	return panel.moveSection(state, index, neighbor, placement)
}

func (panel *outlinePanel) moveSection(state *model, fromIdx, targetIdx int, placement markdownedit.OutlineDropPlacement) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false
	}
	if state.documentComposing(current) || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if !state.flushCardDraft() {
		return false
	}
	source := current.Editor.CommittedString()
	panel.index(current.ID, source)
	state.outlines = panel.entries
	headings := panel.headings()
	plan, ok := markdownedit.PlanOutlineMove(source, current.Newline(), headings, fromIdx, targetIdx, placement)
	if !ok {
		return false
	}
	perm := markdownedit.OutlineMovePermutation(headings, fromIdx, targetIdx, placement)
	return panel.applyOutlinePlan(state, source, plan, perm)
}

func (panel *outlinePanel) shiftSubtree(state *model, index, delta int) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false
	}
	if state.documentComposing(current) || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if !state.flushCardDraft() {
		return false
	}
	source := current.Editor.CommittedString()
	panel.index(current.ID, source)
	state.outlines = panel.entries
	headings := panel.headings()
	plan, ok := markdownedit.PlanOutlineSubtreeShift(source, current.Newline(), headings, index, delta)
	if !ok {
		return false
	}
	perm := make([]int, len(headings))
	for i := range perm {
		perm[i] = i
	}
	return panel.applyOutlinePlan(state, source, plan, perm)
}

func (panel *outlinePanel) applyOutlinePlan(state *model, source string, plan markdownedit.OutlinePlan, perm []int) bool {
	current := state.session.Current()
	if current == nil || len(plan.Patches) == 0 {
		return false
	}

	// Capture outline tree folds and document body folds before mutating source.
	oldEntries := slices.Clone(panel.entries)
	oldOutlineFolded := make(map[string]bool, len(panel.folded))
	for k, folded := range panel.folded {
		if folded {
			oldOutlineFolded[k] = true
		}
	}
	var oldBodyFoldedSlice []int
	oldBodyFolded := make(map[int]bool)
	if v := syncLongDocument(state); v != nil && len(v.position.Folded) > 0 {
		oldBodyFoldedSlice = slices.Clone(v.position.Folded)
		for _, off := range v.position.Folded {
			oldBodyFolded[off] = true
		}
	}

	afterSrc, ok := markdownedit.ApplyOutlinePatches(source, plan.Patches)
	if !ok {
		return false
	}
	patches := make([]session.Patch, len(plan.Patches))
	for i, p := range plan.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	sel := current.Editor.Selection()
	beforeRange := sel
	if current.Editor.Caret() == sel.Start {
		beforeRange = text.Range{Start: sel.End, End: sel.Start}
	}
	destOffset := max(0, min(len(afterSrc), plan.DestStart))
	afterRune := utf8.RuneCountInString(afterSrc[:destOffset])
	afterRange := text.Range{Start: afterRune, End: afterRune}

	if err := current.ApplyPatches(patches, beforeRange, afterRange); err != nil {
		state.message = err.Error()
		return false
	}

	state.resetDocumentView()
	current.Editor.MoveTo(afterRune, false)
	state.viewport.PendingSourceAnchor = afterRune
	nextSource := current.Editor.CommittedString()
	panel.index(current.ID, nextSource)
	state.outlines = panel.entries

	// Migrate both outline tree folds and document body folds after syncing the edit journal.
	v := syncLongDocument(state)
	if len(perm) == len(oldEntries) && len(panel.entries) == len(oldEntries) {
		if len(oldOutlineFolded) > 0 {
			nextOutlineFolded := make(map[string]bool, len(oldOutlineFolded))
			for newIdx, oldIdx := range perm {
				if oldOutlineFolded[oldEntries[oldIdx].anchor] {
					nextOutlineFolded[panel.entries[newIdx].anchor] = true
				}
			}
			panel.folded = nextOutlineFolded
			panel.indexDirty = true
		}
		if v != nil && len(oldBodyFolded) > 0 {
			var nextBodyFolded []int
			for newIdx, oldIdx := range perm {
				if oldBodyFolded[oldEntries[oldIdx].start] {
					nextBodyFolded = append(nextBodyFolded, panel.entries[newIdx].start)
				}
			}
			slices.Sort(nextBodyFolded)
			v.position.Folded = nextBodyFolded
		}
	} else if v != nil && len(oldBodyFoldedSlice) > 0 {
		v.position.Folded = matchSectionFolds(source, nextSource, oldBodyFoldedSlice)
	}

	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	return true
}
