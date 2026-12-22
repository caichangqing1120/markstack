package main

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/viewportmotion"
	"markstack/internal/workspace"
)

var (
	outlineBodyFolds  = controlTree.Sub(page, controlTree.Name("outline-body-folds"))
	sourceFoldBadges  = controlTree.Sub(page, controlTree.Name("source-fold-badges"))
	sourceFoldButtons = controlTree.Sub(page, controlTree.Name("source-fold-buttons"))
	previewFoldBadges = controlTree.Sub(page, controlTree.Name("preview-fold-badges"))
)

func (v *longDocument) foldedSections(s *model) []markdownview.Section {
	if v == nil || len(v.position.Folded) == 0 {
		return nil
	}
	panel := &s.outlinePanel
	panel.index(s.session.Current().ID, v.source)
	spans := v.sections[:0]
	kept := v.position.Folded[:0]
	for _, start := range v.position.Folded {
		i := sort.Search(len(panel.Entries), func(i int) bool { return panel.Entries[i].Start >= start })
		if i < len(panel.Entries) && panel.Entries[i].Start == start {
			span := panel.Section(i)
			if span.Body < span.End {
				spans = append(spans, span)
				kept = append(kept, start)
			}
		}
	}
	v.sections = spans
	v.position.Folded = kept
	return spans
}

func selectedLongRange(s *model) (int, int) {
	doc := s.session.Current()
	if s.mode == renderedMode && (s.rich.active || s.codeBlock.active || s.table.active || s.selection.active) {
		return s.captureViewTarget(doc).Selection.Range()
	}
	if s.mode == readMode && !s.reading.Selection.Empty() && readingSelectionValid(&s.reading, s.mode, s.session.Current()) {
		sel := readingHighlight(&s.reading)
		if sel.first >= 0 && sel.last < len(s.parsed.Blocks) {
			start, end, _ := s.preview.embeds.SourceRange(s.parsed.Blocks[sel.first].Start, s.parsed.Blocks[sel.last].End)
			return start, end
		}
	}
	sel := doc.Editor.Selection()
	return doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
}

// Flush a projection draft before using a displayed source coordinate. A
// coordinate inside replaced text is no longer a reliable navigation target.
func prepareLongJump(s *model, offset int) (int, bool) {
	d := s.session.Current()
	if d == nil || d.Kind != workspace.MarkdownKind || d.ReadOnly() || !s.pendingCompositionFocus().IsZero() || !validViewOffset(d.CommittedText(), offset) {
		return 0, false
	}
	revision := d.Editor.TrackEdits()
	if !s.prepareDocumentNavigation() || s.session.Current() != d {
		return 0, false
	}
	edits, _, ok := d.Editor.EditsSince(revision, nil)
	if !ok {
		return 0, false
	}
	for _, edit := range edits {
		if offset >= edit.Start+edit.Removed {
			offset += edit.Inserted - edit.Removed
		} else if offset > edit.Start {
			return 0, false
		}
	}
	return offset, validViewOffset(d.CommittedText(), offset)
}

// Folding affects presentation only. Move a selection inside the hidden
// section to the heading before accepting any further native text operation.
func toggleSectionFold(s *model, index int) bool {
	d := s.session.Current()
	if d == nil || d.ReadOnly() || d.Kind != workspace.MarkdownKind || !s.pendingCompositionFocus().IsZero() || s.gutter.dragging {
		return false
	}
	panel := &s.outlinePanel
	panel.index(d.ID, d.CommittedText())
	if index < 0 || index >= len(panel.Entries) {
		return false
	}
	target, ok := prepareLongJump(s, panel.Entries[index].Start)
	if !ok {
		return false
	}
	source := d.CommittedText()
	v := syncLongDocument(s)
	panel.index(d.ID, source)
	index = sort.Search(len(panel.Entries), func(i int) bool { return panel.Entries[i].Start >= target })
	if index >= len(panel.Entries) || panel.Entries[index].Start != target {
		return false
	}
	span := panel.Section(index)
	if span.End <= span.Body || strings.TrimSpace(source[span.Body:span.End]) == "" {
		return false
	}
	pos := &v.position
	i, folded := slices.BinarySearch(pos.Folded, span.Heading)
	if folded {
		pos.Folded = slices.Delete(pos.Folded, i, i+1)
	} else {
		if len(pos.Folded) >= session.MaxViewFolds {
			s.message = s.local("折叠章节已达上限，请先展开部分章节", "Expand a section before folding another")
			return false
		}
		a, b := selectedLongRange(s)
		if span.Intersects(a, b, len(source)) || span.Intersects(d.Editor.ByteOffset(d.Editor.Caret()), d.Editor.ByteOffset(d.Editor.Caret()), len(source)) {
			d.Editor.MoveTo(panel.Entries[index].Rune, false)
			s.deactivateRenderedView(d)
			s.codeBlock, s.table = codeBlockEditor{}, tableEditor{}
			s.reading.Selection.Clear()
			s.reading.Dragging = false
			s.viewport.PendingAnchor, s.viewport.PendingSourceAnchor = -1, -1
			s.anchor, s.viewport.SourceAnchor = scrollMotion{}, viewportmotion.Motion{}
		}
		pos.Folded = slices.Insert(pos.Folded, i, span.Heading)
	}
	s.persistence.sessionWriter.markDirty()
	s.preview.layoutKey = previewLayoutKey{}
	s.gutter.hoverBlock = -1
	s.invalidator.Invalidate()
	return true
}

func expandSectionRange(s *model, a, b int) bool {
	v := syncLongDocument(s)
	if v == nil || len(v.position.Folded) == 0 {
		return false
	}
	spans := v.foldedSections(s)
	kept := v.position.Folded[:0]
	for _, span := range spans {
		if !span.Intersects(a, b, len(v.source)) {
			kept = append(kept, span.Heading)
		}
	}
	if len(kept) == len(spans) {
		return false
	}
	v.position.Folded = kept
	s.preview.layoutKey = previewLayoutKey{}
	s.invalidator.Invalidate()
	return true
}

func revealExperienceOffset(s *model, offset int) bool {
	offset, ok := prepareLongJump(s, offset)
	if !ok {
		return false
	}
	d := s.session.Current()
	s.recordNavPoint()
	expandSectionRange(s, offset, offset)
	caret := d.Editor.RuneIndex(offset)
	d.Editor.MoveTo(caret, false)
	s.anchor, s.viewport.SourceAnchor = scrollMotion{}, viewportmotion.Motion{}
	if s.mode == editMode || s.mode == splitMode {
		s.viewport.PendingSourceAnchor = caret
		s.focusRequest = sourceID
		if s.mode == splitMode {
			s.viewport.PendingAnchor = offset
		}
		s.invalidator.Invalidate()
		return true
	}
	return s.focusMarkdownSource(offset, offset, s.mode == renderedMode)
}

// The editor records a local snapshot only after checking that the block
// structure survived the edit. A paragraph change can shift later heading
// offsets but cannot rename a heading or alter the outline hierarchy.
func shiftParagraphOutline(s *model, v *longDocument) {
	panel := &s.outlinePanel
	snap := s.rich.commandSnapshot
	if panel.Source == v.source || s.mode != renderedMode || !s.rich.active || snap == nil || !snap.Local ||
		s.rich.documentID != panel.documentID || s.preview.source != panel.Source || !bytesEqualString(snap.Source, v.source) ||
		len(panel.Source)+snap.LocalDelta != len(v.source) {
		return
	}
	idx := snap.LocalBlockIndex
	if idx < 0 || idx >= len(snap.Blocks) || idx >= len(s.preview.sourceBlocks) {
		return
	}
	oldBlock, newBlock := s.preview.sourceBlocks[idx], snap.Blocks[idx]
	if oldBlock.Kind != markdownedit.Paragraph || newBlock.Kind != oldBlock.Kind || oldBlock.Start != newBlock.Start || oldBlock.End+snap.LocalDelta != newBlock.End {
		return
	}
	runes := utf8.RuneCountInString(newBlock.Visible) - utf8.RuneCountInString(oldBlock.Visible)
	if panel.ShiftAfterEdit(v.source, oldBlock.End, snap.LocalDelta, runes) {
		panel.peek = sectionPreview{}
	}
}

func prepareDocumentFolds(s *model) {
	v := syncLongDocument(s)
	if v != nil {
		shiftParagraphOutline(s, v)
	}
	if v == nil || len(v.position.Folded) == 0 {
		s.preview.folds = nil
		return
	}
	if s.pendingCompositionFocus().IsZero() {
		a, b := selectedLongRange(s)
		expandSectionRange(s, a, b)
		if s.viewport.PendingAnchor >= 0 {
			expandSectionRange(s, s.viewport.PendingAnchor, s.viewport.PendingAnchor)
		}
		if s.viewport.PendingSourceAnchor >= 0 {
			at := v.editor.ByteOffset(min(s.viewport.PendingSourceAnchor, v.editor.RuneCount()))
			expandSectionRange(s, at, at)
		}
	}
	s.preview.folds = v.foldedSections(s)
}

func applySourceFolds(s *model, snapshot *components.CodeEditorSnapshot) {
	if len(s.preview.folds) == 0 {
		return
	}
	// Both the fold anchors and the line map use committed bytes. Native
	// preedit changes only the displayed string until the IME commits.
	s.stats.Update(s.session.Current().CommittedText())
	last := -1
	for _, span := range s.preview.folds {
		header := s.stats.LineAt(span.Body - 1)
		bottom := s.stats.LineAt(span.End - 1)
		if header <= last || bottom <= header {
			continue
		}
		last = bottom
		snapshot.FoldedLines = append(snapshot.FoldedLines, components.CodeEditorFoldRange{Header: header, LastLine: bottom})
		i := sort.Search(len(s.outlinePanel.Entries), func(i int) bool { return s.outlinePanel.Entries[i].Start >= span.Heading })
		snapshot.FoldMarkers = append(snapshot.FoldMarkers, components.CodeEditorFoldMarker{
			Line: header, Collapsed: true, ID: sourceFoldButtons.At(i), PlaceholderID: sourceFoldBadges.At(i), Label: s.local("展开章节正文", "Expand section body"),
		})
	}
}

func checkSourceFoldClick(s *model, c *gfx.Canvas) {
	if id, ok := c.ClickTarget(); ok {
		if i, valid := id.In(sourceFoldBadges); valid && c.Clicked(id) {
			c.AfterPaint(func() { toggleSectionFold(s, i) })
		}
		if i, valid := id.In(sourceFoldButtons); valid && c.Clicked(id) {
			c.AfterPaint(func() { toggleSectionFold(s, i) })
		}
	}
}
