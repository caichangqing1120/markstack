package main

import (
	"github.com/vivaui/viva/text"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
	"markstack/internal/session"
	"unicode/utf8"
)

func orientedHTMLSelection(input *text.Editor) text.Range {
	if input == nil {
		return text.Range{}
	}
	s := input.Selection()
	if input.Caret() == s.Start && s.Start != s.End {
		s.Start, s.End = s.End, s.Start
	}
	return s
}
func (view *richHTMLView) sourceSelection() (editing.Selection, error) {
	if view.pendingSelection != nil {
		return *view.pendingSelection, nil
	}
	if view.atomic {
		return view.selection, nil
	}
	if view.crossSelection != nil {
		s := view.crossSelection
		a, e := richedit.SourceOffset([]byte(view.source), view.parsed.Blocks[s.blockIndex], s.start)
		if e != nil {
			return editing.Selection{}, e
		}
		z, e := richedit.SourceOffset([]byte(view.source), view.parsed.Blocks[s.lastBlock], s.end)
		return editing.TextSelection(a, z), e
	}
	if !view.active || view.input == nil || view.blockIndex >= len(view.parsed.Blocks) {
		return editing.Selection{}, richedit.ErrReadOnlyLeaf
	}
	s := orientedHTMLSelection(view.input)
	value := view.input.CommittedString()
	if view.compositionLive {
		s = view.compositionStart
	}
	b := view.parsed.Blocks[view.blockIndex]
	a, e := richedit.SourceOffset([]byte(view.source), b, byteOffsetOfRune(value, s.Start))
	if e != nil {
		return editing.Selection{}, e
	}
	z, e := richedit.SourceOffset([]byte(view.source), b, byteOffsetOfRune(value, s.End))
	return editing.TextSelection(a, z), e
}
func sourceRuneRange(src string, s editing.Selection) text.Range {
	return text.Range{Start: utf8.RuneCountInString(src[:s.Anchor]), End: utf8.RuneCountInString(src[:s.Head])}
}
func (state *model) applyHTMLCommand(r htmlcommand.Result) error {
	view := &state.html
	d := state.session.Current()
	if r.Err != nil {
		return r.Err
	}
	if d == nil || d.Text() != view.source || d.ID != view.documentID {
		return richedit.ErrStaleLeaf
	}
	before, e := view.sourceSelection()
	if e != nil {
		return e
	}
	next := string(htmlcommand.Apply([]byte(view.source), r.Patches))
	if e = r.Sel.Validate(next); e != nil {
		return e
	}
	patches := make([]session.Patch, len(r.Patches))
	for i, p := range r.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	d.RememberViewSelection(before)
	if e = d.ApplyPatches(patches, sourceRuneRange(view.source, before), sourceRuneRange(next, r.Sel)); e != nil {
		return e
	}
	view.listExit = nil
	d.RememberViewSelection(r.Sel)
	state.restoreHTMLSelection(r.Sel)
	state.message = ""
	state.focusRequest = htmlInputID
	state.invalidator.Invalidate()
	return nil
}
func (state *model) restoreHTMLSelection(s editing.Selection) {
	view := &state.html
	oldBlock, wasActive := view.blockIndex, view.active && !view.atomic
	d := state.session.Current()
	view.source = d.Text()
	view.parsed = richedit.Parse([]byte(view.source))
	view.workspaceMatch = nil
	view.scrollPending = false
	view.crossSelection = nil
	view.blockedSelection = false
	view.compositionLive = false
	view.atomic = false
	view.selection = s
	if s.Card >= 0 || s.IsGap() {
		if s.IsGap() {
			vstart, vend := s.Head, s.Head
			for _, b := range view.parsed.Blocks {
				if s.Gap == editing.GapBeforeBlock && b.Start == s.Head || s.Gap == editing.GapAfterBlock && b.End == s.Head {
					vstart, vend = b.Start, b.End
				}
				for _, l := range b.Leaves {
					if l.ImageSource != "" && (s.Gap == editing.GapBeforeBlock && l.Start == s.Head || s.Gap == editing.GapAfterBlock && l.End == s.Head) {
						vstart, vend = l.Start, l.End
					}
				}
			}
			view.atomicStart, view.atomicEnd = vstart, vend
		}

		view.active = false
		view.atomic = true
		view.input = text.NewEditor("")
		return
	}
	index := -1
	for i, b := range view.parsed.Blocks {
		if s.Head >= b.Start && s.Head <= b.End && !b.ReadOnly && b.Kind != richedit.Image {
			index = i
			break
		}
	}
	if index < 0 {
		view.active = false
		return
	}
	b := view.parsed.Blocks[index]
	a, z := richedit.VisibleOffset([]byte(view.source), b, s.Anchor), richedit.VisibleOffset([]byte(view.source), b, s.Head)
	view.active = true
	view.blockIndex = index
	view.leafIndex, _ = htmlLeafAtVisible(b, z)
	view.refreshLeaf()
	if view.input == nil || !wasActive || oldBlock != index || view.input.String() != b.Visible {
		view.input = text.NewEditor(b.Visible)
	}
	view.input.SetSelection(text.Range{Start: utf8.RuneCountInString(b.Visible[:a]), End: utf8.RuneCountInString(b.Visible[:z])})
	// Restore a cross-block range instead of clamping its anchor to the head block.
	for first, v := range view.parsed.Blocks {
		if s.Anchor >= v.Start && s.Anchor <= v.End && first != index {
			lo, hi := min(first, index), max(first, index)
			if view.canSelectAcrossBlocks(lo, hi) {
				x, y := s.Anchor, s.Head
				if first > index {
					x, y = y, x
				}
				view.crossSelection = &htmlCrossSelection{blockIndex: lo, lastBlock: hi, start: richedit.VisibleOffset([]byte(view.source), view.parsed.Blocks[lo], x), end: richedit.VisibleOffset([]byte(view.source), view.parsed.Blocks[hi], y), source: view.source, documentID: view.documentID}
				view.fillCrossVisible()
			}
			break
		}
	}
}
func (state *model) stepHTMLHistory(undo bool) vivaapp.TextState {
	state.html.listExit = nil
	d := state.session.Current()
	changed := false
	if undo {
		changed = d.Editor.Undo()
	} else {
		changed = d.Editor.Redo()
	}
	if changed {
		if state.html.input != nil {
			if undo {
				state.html.input.Undo()
			} else {
				state.html.input.Redo()
			}
		}
		s, ok := d.ViewSelection()
		if !ok {
			state.html.refreshHTMLSource(d)
			return state.html.nativeTextState()
		}
		state.restoreHTMLSelection(s)
	}
	return state.html.nativeTextState()
}
func (view *richHTMLView) refreshHTMLSource(current *session.Document) {
	view.source = current.Text()
	view.parsed = richedit.Parse([]byte(view.source))
	view.refreshLeaf()
	if view.active && view.blockIndex < len(view.parsed.Blocks) {
		value := view.parsed.Blocks[view.blockIndex].Visible
		if view.input == nil || view.input.String() != value {
			view.input = text.NewEditor(value)
			view.input.MoveTo(view.input.RuneCount(), false)
		}
	}
}
