package main

import (
	"bytes"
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
	if !rich.richComposing() && (current == nil || current.ID != draft.docID || current.Text() != draft.baseSource || current.ReadOnly()) {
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
			c.syncLiveDraftDirty(draft)
			return renderedInputState(rich.input), true
		}
		if draft.dirty {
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
		c.syncLiveDraftDirty(draft)
		return vivaapp.TextStateOf(rich.input), true
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextSelectAll {
		value := rich.input.String()
		if c.state.rich.liveDraftRegionIntact(draft, value) {
			start := utf8.RuneCountInString(value[:draft.viewPrefix])
			end := utf8.RuneCountInString(value[:len(value)-draft.viewSuffix])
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
			c.syncLiveDraftDirty(draft)
			c.commitLiveSpanAfterComposition(draft)
		}
		return vivaapp.TextStateOf(rich.input), true
	}
	if _, composing := rich.input.Composition(); composing {
		return vivaapp.TextStateOf(rich.input), true
	}
	value := rich.input.String()
	if !c.state.rich.liveDraftRegionIntact(draft, value) {
		rich.input = text.NewEditor(previous)
		rich.input.SetSelection(previousSelection)
		return vivaapp.TextStateOf(rich.input), true
	}
	c.syncLiveDraftDirtyValue(draft, value)
	// The native text system repaints from the returned TextState, so queuing
	// another wake here would schedule a redundant redraw on the next pump.
	return renderedInputState(rich.input), true
}

// Verify the edit before applying it to the temporary editor. Rebuilding the
// editor after an out-of-span edit would throw away the draft's undo history.
func (c activeSurfaceController) allowLiveEdit(draft *liveSpanDraft, event vivaapp.TextEvent) bool {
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
	if target.Start < 0 || target.End > input.RuneCount() || start < draft.viewPrefix || end > len(value)-draft.viewSuffix {
		c.liveWarn(draft, "编辑超出当前块范围，已保持原位编辑", "Edit would escape the current block; keep editing in place")
		return false
	}
	if inserted > end-start {
		spanSize := len(value) - draft.viewPrefix - draft.viewSuffix - (end - start) + inserted
		size := len(draft.baseSource) - len(draft.rawOriginal) + spanSize
		if current := c.state.session.Current(); current != nil && !current.FitsSavedSize(size) {
			c.liveWarn(draft, "内容超过文档大小限制，原文未改", "Content exceeds the document size limit; the source is unchanged")
			return false
		}
	}
	return true
}

func (rich *renderedEditor) liveDraftRegionIntact(draft *liveSpanDraft, value string) bool {
	if draft.viewPrefix < 0 || draft.viewPrefix > len(rich.block.Visible) || draft.viewSuffix < 0 || draft.viewSuffix > len(rich.block.Visible)-draft.viewPrefix {
		return false
	}
	prefix := rich.block.Visible[:draft.viewPrefix]
	suffix := ""
	if draft.viewSuffix > 0 {
		suffix = rich.block.Visible[len(rich.block.Visible)-draft.viewSuffix:]
	}
	if len(value) < len(prefix)+len(suffix) || !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, suffix) {
		return false
	}
	return true
}

func (c activeSurfaceController) syncLiveDraftDirty(draft *liveSpanDraft) {
	c.syncLiveDraftDirtyValue(draft, c.state.rich.input.String())
}

func (c activeSurfaceController) syncLiveDraftDirtyValue(draft *liveSpanDraft, value string) {
	if !c.state.rich.liveDraftRegionIntact(draft, value) {
		return
	}
	raw := value[draft.viewPrefix : len(value)-draft.viewSuffix]
	draft.dirty = raw != draft.rawOriginal
	if draft.dirty {
		draft.warnUnclosed = false
	}
}

func (c activeSurfaceController) afterLiveSelection(draft *liveSpanDraft, previous text.Range) vivaapp.TextState {
	s := c.state
	rich := &s.rich
	value := rich.input.String()
	sel := rich.input.Selection()
	if sel.Start != sel.End {
		return vivaapp.TextStateOf(rich.input)
	}
	caret := byteOffsetOfRune(value, sel.Start)
	start, end := draft.viewPrefix, len(value)-draft.viewSuffix
	if caret >= start && caret <= end {
		return vivaapp.TextStateOf(rich.input)
	}
	if c.commitLiveSpan(false) {
		return renderedInputState(rich.input)
	}
	rich.input.SetSelection(previous)
	return vivaapp.TextStateOf(rich.input)
}

func validLiveRaw(kind, raw, baseSource string, span markdownedit.InlineSpan) bool {
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	switch kind {
	case "math":
		open := baseSource[span.MarkerOpen.Start:span.MarkerOpen.End]
		close := baseSource[span.MarkerClose.Start:span.MarkerClose.End]
		if !strings.HasPrefix(raw, open) || !strings.HasSuffix(raw, close) || len(raw) <= len(open)+len(close) {
			return false
		}
		return strings.TrimSpace(raw[len(open):len(raw)-len(close)]) != ""
	case "link":
		if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, ")") {
			return false
		}
		at := strings.Index(raw, "](")
		if at < 0 {
			return false
		}
		url := raw[at+2 : len(raw)-1]
		return url != "" && !strings.ContainsAny(url, " \t\r\n")
	case "code":
		width := 0
		for width < len(raw) && raw[width] == '`' {
			width++
		}
		if width == 0 || len(raw) <= 2*width {
			return false
		}
		marker := strings.Repeat("`", width)
		if !strings.HasSuffix(raw, marker) {
			return false
		}
		content := raw[width : len(raw)-width]
		if strings.ContainsAny(content, "\r\n") {
			return false
		}
		if width == 1 {
			if strings.ContainsRune(content, '`') || !bytes.Equal(bytes.TrimSpace([]byte(content)), []byte(content)) {
				return false
			}
		} else if strings.Contains(content, marker) || strings.HasPrefix(content, "`") || strings.HasSuffix(content, "`") {
			return false
		}
		return true
	}
	return false
}

// liveCandidateSnapshot validates a draft edit through the incremental snapshot
// instead of reparsing the whole document. It confirms the block structure and
// kinds are unchanged, and when requireKind is set that the edited raw span is
// still recognized as the same inline kind at the same source offsets.
func liveCandidateSnapshot(rich *renderedEditor, draft *liveSpanDraft, raw, candidate string, requireKind bool) (*markdownedit.Snapshot, bool) {
	if strings.ContainsAny(raw, "\r\n") {
		return nil, false
	}
	snap := rich.commandSnapshot
	if snap == nil || !bytesEqualString(snap.Source, draft.baseSource) {
		snap = markdownedit.ParseSnapshot([]byte(draft.baseSource))
	}
	if draft.blockIndex < 0 || draft.blockIndex >= len(snap.Blocks) ||
		snap.Blocks[draft.blockIndex].Start != draft.blockStart || snap.Blocks[draft.blockIndex].End != draft.blockEnd {
		return nil, false
	}
	next, err := snap.Reparse(draft.span.Span.Start, draft.span.Span.End, raw, true)
	if err != nil || next == nil || !bytesEqualString(next.Source, candidate) || len(next.Blocks) != len(snap.Blocks) {
		return nil, false
	}
	for index := range next.Blocks {
		if next.Blocks[index].Kind != snap.Blocks[index].Kind {
			return nil, false
		}
	}
	block := next.Blocks[draft.blockIndex]
	// A committed span may deliberately upgrade to syntax the visible editor
	// keeps atomic (for example ``code ` x``); structural safety is checked by
	// the block count, kinds, and the delimiter validation of the raw span.
	if block.Start != draft.blockStart || block.Kind != draft.blockKind || block.IsCard() || block.End > len(candidate) {
		return nil, false
	}
	if !requireKind {
		return next, true
	}
	_, found := editedLiveSpan(block, candidate, draft, raw)
	return next, found
}

func editedLiveSpan(block markdownedit.Block, candidate string, draft *liveSpanDraft, raw string) (markdownedit.InlineSpan, bool) {
	wantStart := draft.span.Span.Start - block.Start
	wantEnd := wantStart + len(raw)
	for _, in := range markdownedit.ParseInlines([]byte(candidate[block.Start:block.End])) {
		if in.Kind == draft.span.Kind && in.Span.Start == wantStart && in.Span.End == wantEnd {
			for _, r := range []*markdownedit.Span{&in.Span, &in.MarkerOpen, &in.Content, &in.MarkerClose} {
				r.Start += block.Start
				r.End += block.Start
			}
			return in, true
		}
	}
	return markdownedit.InlineSpan{}, false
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
