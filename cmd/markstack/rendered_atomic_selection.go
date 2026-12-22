package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

// Atomic ranges come from the source parser, never from visible card text.
// A projected row may show only part of a raw block; all such rows are selected.
func renderedAtomicRange(state *model, row int) (markdownedit.Span, bool) {
	if row < 0 || row >= len(state.parsed.Blocks) {
		return markdownedit.Span{}, false
	}
	current := state.session.Current()
	if current == nil {
		return markdownedit.Span{}, false
	}
	l := markdownedit.NewLocator([]byte(current.Text()))
	r := state.parsed.Blocks[row]
	i := l.BlockAt(r.Start)
	if i < 0 {
		return markdownedit.Span{}, false
	}
	b := l.Blocks[i]
	if b.Editable && !b.IsCard() && b.Kind != markdownedit.Table {
		return markdownedit.Span{}, false
	}
	s := l.Spans[i]
	if r.End < s.Start || r.Start > s.End {
		return markdownedit.Span{}, false
	}
	return s, true
}

func selectRenderedCard(state *model, row int) (gfx.EventResult, bool) {
	s, ok := renderedAtomicRange(state, row)
	current := state.session.Current()
	if !ok || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{}, false
	}
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}, true
	}
	first, last := row, row
	for i, b := range state.parsed.Blocks {
		if b.Start < s.End && b.End > s.Start {
			first, last = min(first, i), max(last, i)
		}
	}
	sel := renderedSelection{active: true, documentID: current.ID, source: current.Text(), first: first, last: last,
		anchorIndex: first, extentIndex: last, firstOffset: 0, lastOffset: len(markdownview.Plain(&state.parsed, last)),
		visible:         current.Text()[s.Start:s.End],
		sourceSelection: editing.Selection{Anchor: s.Start, Head: s.End, Card: s.Start}}
	state.rich, state.table, state.codeBlock = renderedEditor{}, tableEditor{}, codeBlockEditor{}
	state.selection = sel
	prepareAtomicSelectionProjection(state)
	state.rich = renderedEditor{documentID: current.ID, source: current.Text()}
	state.sourceLocation = nil
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}, true
}

func restoreRenderedAtomicSelection(state *model, sel editing.Selection, anchorIndex, anchorCaret int) bool {
	current := state.session.Current()
	if current == nil || sel.Validate(current.Text()) != nil {
		return false
	}
	if sel.Card < 0 && restoreTableTextSourceSelection(state, sel) {
		return true
	}
	if sel.Card < 0 && restoreRenderedTextSelection(state, sel) {
		return true
	}
	a, b := sel.Range()
	first, last := -1, -1
	for i, row := range state.parsed.Blocks {
		if row.End >= a && row.Start < b {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return false
	}
	state.rich = renderedEditor{documentID: current.ID, source: current.Text()}
	state.selection = renderedSelection{active: true, documentID: current.ID, source: current.Text(), sourceSelection: sel,
		first: first, last: last, anchorIndex: first, extentIndex: last, lastOffset: len(markdownview.Plain(&state.parsed, last)), visible: current.Text()[a:b]}
	if anchorIndex >= first && anchorIndex <= last {
		state.selection.anchorIndex = anchorIndex
		state.selection.anchorOffset = byteOffsetOfRune(markdownview.Plain(&state.parsed, anchorIndex), anchorCaret)
	}
	prepareAtomicSelectionProjection(state)
	state.focusRequest = renderedSelectionID
	return true
}

func prepareAtomicSelectionProjection(state *model) {
	state.selection.locator = markdownedit.NewLocator([]byte(state.selection.source))
	state.selection.projection = make([]markdownedit.Span, len(state.parsed.Blocks))
	for i, row := range state.parsed.Blocks {
		state.selection.projection[i] = markdownedit.Span{Start: row.Start, End: row.End}
	}
}

func renderedDeletionSelection(state *model, selection renderedSelection) (editing.Selection, bool) {
	if selection.editable {
		return editing.TextSelection(selection.start, selection.end), true
	}
	s := selection.sourceSelection
	if selection.anchorVirtual != nil {
		return s, false
	}
	if s.Card >= 0 {
		return s, s.Validate(selection.source) == nil
	}
	a, b := s.Range()
	for _, edge := range []struct {
		row, offset int
		start       bool
	}{{selection.first, selection.firstOffset, true}, {selection.last, selection.lastOffset, false}} {
		span, atomic := renderedAtomicRange(state, edge.row)
		if !atomic {
			if edge.row >= 0 && edge.row < len(state.parsed.Blocks) && (edge.start && edge.offset == 0 || !edge.start && edge.offset == len(markdownview.Plain(&state.parsed, edge.row))) {
				l := markdownedit.NewLocator([]byte(selection.source))
				i := l.BlockAt(state.parsed.Blocks[edge.row].Start)
				if i >= 0 {
					if edge.start {
						a = l.Spans[i].Start
					} else {
						b = l.Spans[i].End
					}
				}
			}
			continue
		}
		for i, row := range state.parsed.Blocks {
			if row.Start < span.End && row.End > span.Start && (i < selection.first || i > selection.last) {
				return s, false
			}
		}
		if edge.start {
			if edge.offset != 0 {
				return s, false
			}
			a = span.Start
		} else {
			if edge.offset != len(markdownview.Plain(&state.parsed, edge.row)) {
				return s, false
			}
			b = span.End
		}
	}
	l := markdownedit.NewLocator([]byte(selection.source))
	atomic := false
	for i, block := range l.Blocks {
		span := l.Spans[i]
		if span.Start >= b || span.End <= a {
			continue
		}
		if block.Kind == markdownedit.Table {
			if span.Start < a || span.End > b {
				return s, false
			}
			atomic = true
		}
		if !block.Editable || block.IsCard() {
			if span.Start < a || span.End > b {
				return s, false
			}
			atomic = true
		}
	}
	if !atomic {
		return s, false
	} // keep existing style-boundary protections
	s = editing.TextSelection(a, b)
	return s, s.Validate(selection.source) == nil
}
