package main

import (
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	outlineBodyFolds  = controlTree.Sub(page, controlTree.Name("outline-body-folds"))
	sourceFoldBadges  = controlTree.Sub(page, controlTree.Name("source-fold-badges"))
	sourceFoldButtons = controlTree.Sub(page, controlTree.Name("source-fold-buttons"))
	previewFoldBadges = controlTree.Sub(page, controlTree.Name("preview-fold-badges"))
)

type sectionSpan struct {
	heading, body, end int
}

func (panel *outlinePanel) section(index int) sectionSpan {
	if index < 0 || index >= len(panel.entries) {
		return sectionSpan{}
	}
	heading, end := outlineSectionRange(panel.source, panel.entries, index)
	start := heading
	if index < len(panel.headingEnds) {
		start = max(heading, min(panel.headingEnds[index], end))
	}
	for start > heading && (panel.source[start-1] == '\n' || panel.source[start-1] == '\r') {
		start--
	}
	if pos := strings.IndexAny(panel.source[start:end], "\r\n"); pos >= 0 {
		start += pos + 1
		if start < end && panel.source[start-1] == '\r' && panel.source[start] == '\n' {
			start++
		}
	} else {
		start = end
	}
	return sectionSpan{heading: heading, body: start, end: end}
}

func (span sectionSpan) intersects(a, b, size int) bool {
	if span.end <= span.body {
		return false
	}
	if a > b {
		a, b = b, a
	}
	return b >= span.body && (a < span.end || a == size && span.end == size)
}

func (v *longDocument) foldedSections(s *model) []sectionSpan {
	if v == nil || len(v.position.Folded) == 0 {
		return nil
	}
	panel := &s.outlinePanel
	panel.index(s.session.Current().ID, v.source)
	spans := v.sections[:0]
	kept := v.position.Folded[:0]
	for _, start := range v.position.Folded {
		i := sort.Search(len(panel.entries), func(i int) bool { return panel.entries[i].start >= start })
		if i < len(panel.entries) && panel.entries[i].start == start {
			span := panel.section(i)
			if span.body < span.end {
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
	if s.mode == readMode && !s.readingSelection.Empty() && s.readingSelectionValid() {
		sel := s.readingHighlight()
		if sel.first >= 0 && sel.last < len(s.parsed.Blocks) {
			return s.parsed.Blocks[sel.first].Start, s.parsed.Blocks[sel.last].End
		}
	}
	sel := doc.Editor.Selection()
	return doc.Editor.ByteOffset(sel.Start), doc.Editor.ByteOffset(sel.End)
}

// Folding affects presentation only. Move a selection inside the hidden
// section to the heading before accepting any further native text operation.
func toggleSectionFold(s *model, index int) bool {
	d := s.session.Current()
	if d == nil || d.ReadOnly() || d.Kind != workspace.MarkdownKind || !s.pendingCompositionFocus().IsZero() || s.gutter.dragging {
		return false
	}
	source := d.Editor.CommittedString()
	if !s.prepareDocumentNavigation() || source != d.Editor.CommittedString() {
		return false
	}
	v := syncLongDocument(s)
	panel := &s.outlinePanel
	panel.index(d.ID, source)
	span := panel.section(index)
	if span.end <= span.body || strings.TrimSpace(source[span.body:span.end]) == "" {
		return false
	}
	pos := &v.position
	i, folded := slices.BinarySearch(pos.Folded, span.heading)
	if folded {
		pos.Folded = slices.Delete(pos.Folded, i, i+1)
	} else {
		if len(pos.Folded) >= session.MaxViewFolds {
			s.message = s.local("折叠章节已达上限，请先展开部分章节", "Expand a section before folding another")
			return false
		}
		a, b := selectedLongRange(s)
		if span.intersects(a, b, len(source)) || span.intersects(d.Editor.ByteOffset(d.Editor.Caret()), d.Editor.ByteOffset(d.Editor.Caret()), len(source)) {
			d.Editor.MoveTo(panel.entries[index].Rune, false)
			s.deactivateRenderedView(d)
			s.codeBlock, s.table = codeBlockEditor{}, tableEditor{}
			s.readingSelection.Clear()
			s.readingDragging = false
			s.pendingAnchor, s.pendingSourceAnchor = -1, -1
			s.anchor, s.sourceAnchor = scrollMotion{}, scrollMotion{}
		}
		pos.Folded = slices.Insert(pos.Folded, i, span.heading)
	}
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
		if !span.intersects(a, b, len(v.source)) {
			kept = append(kept, span.heading)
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
	d := s.session.Current()
	if d == nil || d.Kind != workspace.MarkdownKind || d.ReadOnly() || !s.pendingCompositionFocus().IsZero() {
		return false
	}
	source := d.Editor.CommittedString()
	if !validViewOffset(source, offset) || !s.prepareDocumentNavigation() || d.Editor.CommittedString() != source {
		return false
	}
	s.recordNavPoint()
	expandSectionRange(s, offset, offset)
	caret := d.Editor.RuneIndex(offset)
	d.Editor.MoveTo(caret, false)
	s.anchor, s.sourceAnchor = scrollMotion{}, scrollMotion{}
	if s.mode == editMode || s.mode == splitMode {
		s.pendingSourceAnchor = caret
		s.focusRequest = sourceID
		if s.mode == splitMode {
			s.pendingAnchor = offset
		}
		s.invalidator.Invalidate()
		return true
	}
	return s.focusMarkdownSource(offset, offset, s.mode == renderedMode)
}

func prepareDocumentFolds(s *model) {
	v := syncLongDocument(s)
	if v == nil || len(v.position.Folded) == 0 {
		s.preview.folds = nil
		return
	}
	if s.pendingCompositionFocus().IsZero() {
		a, b := selectedLongRange(s)
		expandSectionRange(s, a, b)
		if s.pendingAnchor >= 0 {
			expandSectionRange(s, s.pendingAnchor, s.pendingAnchor)
		}
		if s.pendingSourceAnchor >= 0 {
			at := v.editor.ByteOffset(min(s.pendingSourceAnchor, v.editor.RuneCount()))
			expandSectionRange(s, at, at)
		}
	}
	s.preview.folds = v.foldedSections(s)
}

func applySourceFolds(s *model, snapshot *components.CodeEditorSnapshot) {
	if len(s.preview.folds) == 0 || s.session.Current().Composing() {
		return
	}
	last := -1
	for _, span := range s.preview.folds {
		header := s.stats.lineAt(span.body - 1)
		bottom := s.stats.lineAt(span.end - 1)
		if header <= last || bottom <= header {
			continue
		}
		last = bottom
		snapshot.FoldedLines = append(snapshot.FoldedLines, components.CodeEditorFoldRange{Header: header, LastLine: bottom})
		i := sort.Search(len(s.outlinePanel.entries), func(i int) bool { return s.outlinePanel.entries[i].start >= span.heading })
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
