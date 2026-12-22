package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/grapheme"
	"markstack/internal/markdownedit"
)

func (c activeSurfaceController) onLiveSpanText(event vivaapp.TextEvent) (vivaapp.TextState, bool) {
	s := c.state
	rich := &s.rich
	draft := rich.revealState.live
	if draft == nil || rich.input == nil {
		return vivaapp.TextState{}, false
	}
	current := s.session.Current()
	// Let an active input method finish or cancel in its temporary editor.
	// The commit path checks the source revision again before writing.
	if !rich.richComposing() && (current == nil || current.ID != draft.DocumentID || current.Text() != draft.BaseSource || current.ReadOnly()) {
		c.handleStaleLiveSpan(draft)
		return vivaapp.TextStateOf(rich.input), true
	}
	marked, wasComposing := rich.input.Composition()
	if wasComposing {
		switch event.Kind {
		case vivaapp.TextInsert, vivaapp.TextSetMarked:
			// Replacing a different range would commit the old marked text
			// implicitly before the IME's update.
			if event.HasReplacement && (event.Replacement.Start > marked.Start || event.Replacement.End < marked.End) {
				return vivaapp.TextStateOf(rich.input), true
			}
		case vivaapp.TextUnmark, vivaapp.TextCancelComposition:
			event.HasReplacement = false
		default:
			return vivaapp.TextStateOf(rich.input), true
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo) {
		// The temporary editor owns uncommitted changes. Undoing the
		// document here would discard the span and revert an older edit.
		if event.Command == vivaapp.TextUndo && rich.input.CanUndo() ||
			event.Command == vivaapp.TextRedo && rich.input.CanRedo() {
			event.Apply(rich.input)
			draft.Track(rich.block.Visible, rich.input.String())
			return renderedInputState(rich.input), true
		}
		if draft.Dirty {
			return vivaapp.TextStateOf(rich.input), true
		}
		return s.stepSourceHistory(event.Command, false), true
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextInsertNewline || event.Command == vivaapp.TextInsertLineBreak) {
		c.commitLiveSpan(false)
		return renderedInputState(rich.input), true
	}
	if event.Kind == vivaapp.TextCancelComposition {
		event.Apply(rich.input)
		draft.Track(rich.block.Visible, rich.input.String())
		return vivaapp.TextStateOf(rich.input), true
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextSelectAll {
		value := rich.input.String()
		if _, ok := draft.Extract(rich.block.Visible, value); ok {
			start := utf8.RuneCountInString(value[:draft.ViewPrefix])
			end := utf8.RuneCountInString(value[:len(value)-draft.ViewSuffix])
			rich.input.SetSelection(text.Range{Start: start, End: end})
			return vivaapp.TextStateOf(rich.input), true
		}
	}
	if !c.allowLiveEdit(draft, event) {
		return renderedInputState(rich.input), true
	}
	previous := rich.input.String()
	previousSelection := rich.input.Selection()
	if event.Kind == vivaapp.TextSetSelection && !wasComposing {
		event.Apply(rich.input)
		return c.afterLiveSelection(draft, previousSelection), true
	}
	event.Apply(rich.input)
	if wasComposing {
		if _, composing := rich.input.Composition(); !composing {
			draft.Track(rich.block.Visible, rich.input.String())
			c.commitLiveSpanAfterComposition(draft)
		}
		return vivaapp.TextStateOf(rich.input), true
	}
	if _, composing := rich.input.Composition(); composing {
		return vivaapp.TextStateOf(rich.input), true
	}
	value := rich.input.String()
	if !draft.Track(rich.block.Visible, value) {
		rich.input = text.NewEditor(previous)
		rich.input.SetSelection(previousSelection)
		return vivaapp.TextStateOf(rich.input), true
	}
	// The native text system repaints from the returned TextState, so queuing
	// another wake here would schedule a redundant redraw on the next pump.
	return renderedInputState(rich.input), true
}

// Verify the edit before applying it to the temporary editor. Rebuilding the
// editor after an out-of-span edit would throw away the draft's undo history.
func (c activeSurfaceController) allowLiveEdit(draft *markdownedit.InlineDraft, event vivaapp.TextEvent) bool {
	input := c.state.rich.input
	inserted := 0
	switch event.Kind {
	case vivaapp.TextPaste, vivaapp.TextInsert, vivaapp.TextSetMarked:
		if strings.ContainsAny(event.Text, "\x00\r\n") || !utf8.ValidString(event.Text) {
			c.liveWarn(draft, "行内编辑只接受单行文本，草稿未变", "Inline edits require a single line of text. Draft unchanged.")
			return false
		}
		inserted = len(event.Text)
	case vivaapp.TextCommandEvent:
		switch event.Command {
		case vivaapp.TextInsertTab:
			inserted = 1
		case vivaapp.TextDeleteBackward, vivaapp.TextDeleteForward,
			vivaapp.TextDeleteWordBackward, vivaapp.TextDeleteWordForward,
			vivaapp.TextDeleteToLineStart, vivaapp.TextDeleteToLineEnd:
		default:
			return true
		}
	default:
		return true
	}

	value := input.String()
	target := input.Selection()
	if marked, composing := input.Composition(); composing {
		target = marked
	}
	if event.HasReplacement {
		target = text.Range{Start: min(event.Replacement.Start, event.Replacement.End), End: max(event.Replacement.Start, event.Replacement.End)}
	}
	start, end := input.ByteOffset(target.Start), input.ByteOffset(target.End)
	if event.Kind == vivaapp.TextCommandEvent && start == end && inserted == 0 {
		switch event.Command {
		case vivaapp.TextDeleteBackward:
			start = grapheme.Previous(value, start)
		case vivaapp.TextDeleteForward:
			end = grapheme.Next(value, end)
		default:
			// Let Viva resolve word and line boundaries without changing the
			// actual selection, undo grouping or marked text.
			probe := text.NewEditor(value)
			probe.MoveTo(target.Start, false)
			event.Apply(probe)
			start = probe.ByteOffset(probe.Caret())
			end = start + len(value) - len(probe.String())
		}
	}
	if target.Start < 0 || target.End > input.RuneCount() || start < draft.ViewPrefix || end > len(value)-draft.ViewSuffix {
		c.liveWarn(draft, "编辑超出当前块范围，已保持原位编辑", "Edit would escape the current block; keep editing in place")
		return false
	}
	if inserted > end-start {
		spanSize := len(value) - draft.ViewPrefix - draft.ViewSuffix - (end - start) + inserted
		size := len(draft.BaseSource) - len(draft.RawOriginal) + spanSize
		if current := c.state.session.Current(); current != nil && !current.FitsSavedSize(size) {
			c.liveWarn(draft, "内容超过文档大小限制，原文未改", "Content exceeds the document size limit; the source is unchanged")
			return false
		}
	}
	return true
}

func (c activeSurfaceController) afterLiveSelection(draft *markdownedit.InlineDraft, previous text.Range) vivaapp.TextState {
	s := c.state
	rich := &s.rich
	value := rich.input.String()
	sel := rich.input.Selection()
	if sel.Start != sel.End {
		return vivaapp.TextStateOf(rich.input)
	}
	caret := byteOffsetOfRune(value, sel.Start)
	start, end := draft.ViewPrefix, len(value)-draft.ViewSuffix
	if caret >= start && caret <= end {
		return vivaapp.TextStateOf(rich.input)
	}
	if c.commitLiveSpan(false) {
		return renderedInputState(rich.input)
	}
	rich.input.SetSelection(previous)
	return vivaapp.TextStateOf(rich.input)
}

func liveSelectionMoveCommand(command vivaapp.TextCommand) bool {
	switch command {
	case vivaapp.TextMoveLeft, vivaapp.TextMoveRight,
		vivaapp.TextMoveLeftAndModifySelection, vivaapp.TextMoveRightAndModifySelection,
		vivaapp.TextMoveLineStart, vivaapp.TextMoveLineEnd,
		vivaapp.TextMoveLineStartAndModifySelection, vivaapp.TextMoveLineEndAndModifySelection,
		vivaapp.TextMoveDocumentStart, vivaapp.TextMoveDocumentEnd,
		vivaapp.TextMoveWordLeft, vivaapp.TextMoveWordRight,
		vivaapp.TextMoveWordLeftAndModifySelection, vivaapp.TextMoveWordRightAndModifySelection:
		return true
	}
	return false
}
