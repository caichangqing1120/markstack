package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
)

// liveSpanEditRange and liveSpanFitsSavedSize wrap the document guards for
// tests that exercise the forced-commit failure paths.
var (
	liveSpanEditRange = func(document *session.Document, start, end int, raw string) error {
		return document.EditRange(start, end, raw)
	}
	liveSpanFitsSavedSize = func(document *session.Document, size int) bool {
		return document.FitsSavedSize(size)
	}
)

func (c activeSurfaceController) commitLiveSpan(force bool) bool {
	s := c.state
	rich := &s.rich
	draft := rich.revealState.live
	if draft == nil || rich.input == nil {
		return true
	}
	if rich.richComposing() {
		return false
	}
	current := s.session.Current()
	if current == nil || current.ID != draft.DocumentID || current.Text() != draft.BaseSource || current.ReadOnly() {
		return c.handleStaleLiveSpan(draft)
	}
	value := rich.input.String()
	raw, intact := draft.Extract(rich.block.Visible, value)
	if !intact {
		c.liveWarn(draft, "语法未闭合，保持原位编辑（Esc 还原）", "Unclosed syntax; keep editing in place (Esc to revert)")
		return false
	}
	if raw == draft.RawOriginal && !draft.Dirty {
		c.exitLiveSpan(true)
		return true
	}
	requireKind := !force
	if !force && !draft.ValidSource(raw) {
		c.liveWarn(draft, "语法未闭合，保持原位编辑（Esc 还原）", "Unclosed syntax; keep editing in place (Esc to revert)")
		return false
	}
	candidate := draft.BaseSource[:draft.Span.Span.Start] + raw + draft.BaseSource[draft.Span.Span.End:]
	nextSnapshot, safe := draft.CandidateSnapshot(rich.commandSnapshot, raw, candidate, requireKind)
	if !safe {
		c.liveWarn(draft, "编辑超出当前块范围，已保持原位编辑", "Edit would escape the current block; keep editing in place")
		return false
	}
	// A failed forced commit keeps the draft, its editor focus, and the live
	// span in place so callers can block surface switches instead of losing
	// the typed text.
	if !liveSpanFitsSavedSize(current, len(candidate)) {
		s.message = s.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; the source is unchanged")
		return false
	}
	if err := liveSpanEditRange(current, draft.Span.Span.Start, draft.Span.Span.End, raw); err != nil {
		s.message = err.Error()
		return false
	}
	c.finishLiveCommit(draft, raw, nextSnapshot)
	return true
}

func (c activeSurfaceController) handleStaleLiveSpan(draft *markdownedit.InlineDraft) bool {
	if !draft.Dirty && !c.state.rich.richComposing() {
		c.exitLiveSpan(false)
		return true
	}
	c.liveWarn(draft, "原文已变化，保留行内草稿（Esc 放弃）", "Source changed. Inline draft kept (Esc to discard)")
	return false
}

func (c activeSurfaceController) liveWarn(draft *markdownedit.InlineDraft, zh, en string) {
	s := c.state
	draft.WarnUnclosed = true
	s.message = s.local(zh, en)
	s.invalidator.Invalidate()
}

func (c activeSurfaceController) finishLiveCommit(draft *markdownedit.InlineDraft, raw string, nextSnapshot *markdownedit.Snapshot) {
	s := c.state
	rich := &s.rich
	current := s.session.Current()
	rich.revealState.live = nil
	rich.revealState.source = ""
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	rich.caretState.inlineExit = 0
	rich.caretState.exitByEnd = false
	rich.caretState.upstream = false
	rich.caretState.fromPointer = false
	rich.wrapCache.mixed = false
	rich.wrapCache.goalActive = false
	rich.typed = true
	if current == nil {
		s.invalidator.Invalidate()
		return
	}
	source := current.Text()
	before := draft.BaseSource
	if before == "" {
		before = rich.source
	}
	// Keep stats and the outline on their incremental paths; the preview patch
	// below reuses the same local snapshot without a full document parse.
	s.stats.ApplyLocalLineEdit(before, source, draft.Span.Span.Start, draft.Span.Span.End, draft.Span.Span.Start+len(raw))
	s.outlinePanel.applyTypingShift(before, source, draft.Span.Span.Start, draft.Span.Span.End, draft.BlockKind == markdownedit.Heading)
	if nextSnapshot == nil || !bytesEqualString(nextSnapshot.Source, source) {
		nextSnapshot = draft.CommitSnapshot(rich.commandSnapshot, source, raw)
	}
	blocks := nextSnapshot.Blocks
	index := draft.BlockIndex
	if index < 0 || index >= len(blocks) || blocks[index].Kind != draft.BlockKind {
		index = -1
		for i, b := range blocks {
			if b.Start == draft.BlockStart && b.Kind == draft.BlockKind {
				index = i
				break
			}
		}
	}
	rich.source = source
	rich.commandSnapshot = nextSnapshot
	if index >= 0 && index < len(blocks) {
		oldVisible := rich.block.Visible
		rich.sourceIndex = index
		rich.block = blocks[index]
		rich.input = text.NewEditor(rich.block.Visible)
		caret := draft.CommittedCaret(oldVisible, rich.block.Visible)
		rich.input.MoveTo(utf8.RuneCountInString(rich.block.Visible[:caret]), false)
	}
	s.message = ""
	s.rememberCurrentView(false)
	s.invalidator.Invalidate()
}

func (c activeSurfaceController) exitLiveSpan(restore bool) {
	s := c.state
	rich := &s.rich
	draft := rich.revealState.live
	if draft == nil {
		return
	}
	rich.liveSuppress = false
	if restore {
		locator := markdownedit.NewLocator([]byte(rich.source))
		if bi := locator.BlockAt(rich.block.Start); bi >= 0 && bi < len(locator.Blocks) {
			rich.liveSuppress = true
			rich.liveSuppressBlock = rich.block.Start
			rich.liveSuppressCaret = locator.VisibleToSource(bi, min(draft.CaretVisible, len(rich.block.Visible)))
		}
	}
	rich.revealState.live = nil
	rich.revealState.source = ""
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	rich.caretState.inlineExit = 0
	rich.caretState.exitByEnd = false
	rich.caretState.upstream = false
	rich.wrapCache.mixed = false
	rich.wrapCache.goalActive = false
	if restore && rich.input != nil {
		rich.input = text.NewEditor(rich.block.Visible)
		caret := max(0, min(draft.CaretVisible, len(rich.block.Visible)))
		rich.input.MoveTo(utf8.RuneCountInString(rich.block.Visible[:caret]), false)
	}
	s.invalidator.Invalidate()
}

func (c activeSurfaceController) cancelLiveSpan() bool {
	s := c.state
	if s == nil || s.rich.revealState.live == nil || s.rich.richComposing() {
		return false
	}
	c.exitLiveSpan(true)
	s.message = ""
	return true
}

func (c activeSurfaceController) flushLiveInlineSpan() bool {
	s := c.state
	if s == nil || s.rich.revealState.live == nil {
		return true
	}
	return c.commitLiveSpan(true)
}

// commitLiveSpanAfterComposition applies an IME commit atomically to the
// document while keeping the live span editor active on the rebased source.
func (c activeSurfaceController) commitLiveSpanAfterComposition(draft *markdownedit.InlineDraft) {
	s := c.state
	rich := &s.rich
	value := rich.input.String()
	raw, intact := draft.Extract(rich.block.Visible, value)
	if !intact {
		return
	}
	if raw == draft.RawOriginal {
		draft.Dirty = false
		return
	}
	current := s.session.Current()
	if current == nil || current.ID != draft.DocumentID || current.Text() != draft.BaseSource || current.ReadOnly() {
		return
	}
	candidate := draft.BaseSource[:draft.Span.Span.Start] + raw + draft.BaseSource[draft.Span.Span.End:]
	nextSnapshot, safe := draft.CandidateSnapshot(rich.commandSnapshot, raw, candidate, false)
	if strings.ContainsAny(raw, "\r\n") || !safe || !current.FitsSavedSize(len(candidate)) {
		return
	}
	if err := current.EditRange(draft.Span.Span.Start, draft.Span.Span.End, raw); err != nil {
		s.message = err.Error()
		return
	}
	block := nextSnapshot.Blocks[draft.BlockIndex]
	span, present := markdownedit.EditedInlineSpan(block, candidate, draft, raw)
	if !present {
		// An IME replacement may remove the delimiters entirely. The text
		// was committed, but the old marker ranges no longer name a span.
		c.finishLiveCommit(draft, raw, nextSnapshot)
		return
	}
	rich.input.ClearHistory()
	draft.BaseSource = current.Text()
	draft.Span = span
	draft.BlockEnd = block.End
	if span.Kind == "link" {
		draft.LinkAddress = resolvedInlineLinkAddress(span)
		draft.LabelFrom, draft.LabelTo = draft.ViewPrefix, len(block.Visible)-draft.ViewSuffix
	}
	draft.RawOriginal = raw
	draft.Dirty = false
	draft.WarnUnclosed = false
	rich.source = draft.BaseSource
	rich.commandSnapshot = nextSnapshot
	rich.block = block
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	s.outlinePanel.source = ""
	s.preview.layoutKey = previewLayoutKey{}
	s.invalidator.Invalidate()
}
