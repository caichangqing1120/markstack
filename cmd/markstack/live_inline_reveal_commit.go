package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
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
	if current == nil || current.ID != draft.docID || current.Text() != draft.baseSource || current.ReadOnly() {
		c.exitLiveSpan(false)
		return true
	}
	value := rich.input.String()
	if !c.liveDraftRegionIntact(draft, value) {
		if force {
			c.exitLiveSpan(true)
			return true
		}
		c.liveWarn(draft, "语法未闭合，保持原位编辑（Esc 还原）", "Unclosed syntax; keep editing in place (Esc to revert)")
		return false
	}
	raw := value[draft.viewPrefix : len(value)-draft.viewSuffix]
	if raw == draft.rawOriginal && !draft.dirty {
		c.exitLiveSpan(true)
		return true
	}
	requireKind := !force
	if !force && !validLiveRaw(draft.span.Kind, raw, draft.baseSource, draft.span) {
		c.liveWarn(draft, "语法未闭合，保持原位编辑（Esc 还原）", "Unclosed syntax; keep editing in place (Esc to revert)")
		return false
	}
	candidate := draft.baseSource[:draft.span.Span.Start] + raw + draft.baseSource[draft.span.Span.End:]
	nextSnapshot, safe := liveCandidateSnapshot(rich, draft, raw, candidate, requireKind)
	if !safe {
		if force {
			c.exitLiveSpan(true)
			return true
		}
		c.liveWarn(draft, "编辑超出当前块范围，已保持原位编辑", "Edit would escape the current block; keep editing in place")
		return false
	}
	if !current.FitsSavedSize(len(candidate)) {
		s.message = s.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; the source is unchanged")
		if force {
			c.exitLiveSpan(true)
			return true
		}
		return false
	}
	if err := current.EditRange(draft.span.Span.Start, draft.span.Span.End, raw); err != nil {
		s.message = err.Error()
		if force {
			c.exitLiveSpan(true)
			return true
		}
		return false
	}
	c.finishLiveCommit(draft, raw, nextSnapshot)
	return true
}

func (c activeSurfaceController) liveWarn(draft *liveSpanDraft, zh, en string) {
	s := c.state
	draft.warnUnclosed = true
	s.message = s.local(zh, en)
	s.invalidator.Invalidate()
}

func (c activeSurfaceController) finishLiveCommit(draft *liveSpanDraft, raw string, nextSnapshot *markdownedit.Snapshot) {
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
	before := draft.baseSource
	if before == "" {
		before = rich.source
	}
	// Keep stats and the outline on their incremental paths; the preview patch
	// below reuses the same local snapshot without a full document parse.
	s.stats.applyLocalLineEdit(before, source, draft.span.Span.Start, draft.span.Span.End, draft.span.Span.Start+len(raw))
	s.outlinePanel.applyTypingShift(before, source, draft.span.Span.Start, draft.span.Span.End, draft.blockKind == markdownedit.Heading)
	if nextSnapshot == nil || !bytesEqualString(nextSnapshot.Source, source) {
		nextSnapshot = liveCommitSnapshot(rich, draft, source, raw)
	}
	blocks := nextSnapshot.Blocks
	index := draft.blockIndex
	if index < 0 || index >= len(blocks) || blocks[index].Kind != draft.blockKind {
		index = -1
		for i, b := range blocks {
			if b.Start == draft.blockStart && b.Kind == draft.blockKind {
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
		caret := liveCommitCaret(oldVisible, rich.block.Visible, draft)
		rich.input.MoveTo(utf8.RuneCountInString(rich.block.Visible[:caret]), false)
	}
	s.message = ""
	s.rememberCurrentView(false)
	s.invalidator.Invalidate()
}

func liveCommitSnapshot(rich *renderedEditor, draft *liveSpanDraft, source, raw string) *markdownedit.Snapshot {
	snap := rich.commandSnapshot
	if snap == nil || !bytesEqualString(snap.Source, draft.baseSource) {
		snap = markdownedit.ParseSnapshot([]byte(draft.baseSource))
	}
	if next, err := snap.Reparse(draft.span.Span.Start, draft.span.Span.End, raw, true); err == nil && next != nil && bytesEqualString(next.Source, source) {
		return next
	}
	return markdownedit.ParseSnapshot([]byte(source))
}

// liveCommitCaret maps the edited span's visible end onto the committed block.
// The visible prefix and suffix around the span stay unchanged in both the
// raw-visible (math) and label-visible (link/code) projections.
func liveCommitCaret(oldVisible, newVisible string, draft *liveSpanDraft) int {
	if draft.viewPrefix >= 0 && draft.viewPrefix <= len(oldVisible) &&
		draft.viewSuffix >= 0 && draft.viewPrefix+draft.viewSuffix <= len(oldVisible) &&
		strings.HasPrefix(newVisible, oldVisible[:draft.viewPrefix]) &&
		strings.HasSuffix(newVisible, oldVisible[len(oldVisible)-draft.viewSuffix:]) &&
		draft.viewPrefix <= len(newVisible)-draft.viewSuffix {
		return len(newVisible) - draft.viewSuffix
	}
	return len(newVisible)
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
			rich.liveSuppressCaret = locator.VisibleToSource(bi, min(draft.caretVisible, len(rich.block.Visible)))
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
		caret := max(0, min(draft.caretVisible, len(rich.block.Visible)))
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

// unwrapRenderedInline atomically removes one layer of a closed symmetric
// inline marker pair on Backspace/Delete at the four collision boundaries.

// commitLiveSpanAfterComposition applies an IME commit atomically to the
// document while keeping the live span editor active on the rebased source.
func (c activeSurfaceController) commitLiveSpanAfterComposition(draft *liveSpanDraft) {
	s := c.state
	rich := &s.rich
	value := rich.input.String()
	if !c.liveDraftRegionIntact(draft, value) {
		return
	}
	raw := value[draft.viewPrefix : len(value)-draft.viewSuffix]
	if raw == draft.rawOriginal {
		draft.dirty = false
		return
	}
	current := s.session.Current()
	if current == nil || current.ID != draft.docID || current.Text() != draft.baseSource || current.ReadOnly() {
		return
	}
	candidate := draft.baseSource[:draft.span.Span.Start] + raw + draft.baseSource[draft.span.Span.End:]
	nextSnapshot, safe := liveCandidateSnapshot(rich, draft, raw, candidate, false)
	if strings.ContainsAny(raw, "\r\n") || !safe || !current.FitsSavedSize(len(candidate)) {
		return
	}
	if err := current.EditRange(draft.span.Span.Start, draft.span.Span.End, raw); err != nil {
		s.message = err.Error()
		return
	}
	delta := len(raw) - (draft.span.Span.End - draft.span.Span.Start)
	draft.baseSource = current.Text()
	draft.span.Content.End += delta
	draft.span.MarkerClose.Start += delta
	draft.span.MarkerClose.End += delta
	draft.span.Span.End += delta
	draft.blockEnd += delta
	draft.rawOriginal = raw
	draft.dirty = false
	draft.warnUnclosed = false
	rich.source = draft.baseSource
	rich.commandSnapshot = nextSnapshot
	blocks := nextSnapshot.Blocks
	if draft.blockIndex >= 0 && draft.blockIndex < len(blocks) {
		rich.block = blocks[draft.blockIndex]
	}
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	s.outlinePanel.source = ""
	s.preview.layoutKey = previewLayoutKey{}
	s.invalidator.Invalidate()
}
