package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/editorcore"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// A window owns its live journals. Only immutable snapshots reach the writer.
type longDocument struct {
	editor        *text.Editor
	document      *session.Document
	source        string
	revision      uint64
	marked        bool
	changed       bool
	position      session.DocumentView
	restoreScroll bool
	restoreAnchor bool
	restoreCaret  bool
	sections      []markdownview.Section
}

var longDocumentModes = map[viewMode]string{editMode: "source", renderedMode: "rendered", splitMode: "split", readMode: "read"}

func longDocumentCaret(s *model, d *session.Document) int {
	if s.mode == renderedMode && d.Kind == workspace.MarkdownKind && !s.documentComposing(d) {
		rich := &s.rich
		if rich.active && rich.documentID == d.ID && rich.source == d.CommittedText() && rich.input != nil && !rich.virtual && rich.revealState.active == nil && !rich.atInlineExit() && rich.input.String() == rich.block.Visible {
			pos := rich.block.CaretSourceOffsetIn(rich.source, rich.input.ByteOffset(rich.input.Caret()))
			if validViewOffset(rich.source, pos) {
				return pos
			}
		}
		if d == s.session.Current() && (s.table.active || s.codeBlock.active || s.selection.active || rich.active) {
			target := s.captureViewTarget(d)
			if validViewOffset(d.CommittedText(), target.Selection.Head) {
				return target.Selection.Head
			}
		}
	}
	return d.Editor.ByteOffset(d.Editor.Caret())
}

func validViewOffset(source string, offset int) bool {
	return offset >= 0 && offset <= len(source) && (offset == len(source) || utf8.RuneStart(source[offset]))
}

func viewDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:16])
}

func (v *longDocument) snapshot() session.DocumentView {
	result := v.position
	result.Folded = slices.Clone(v.position.Folded)
	result.Edits = slices.Clone(v.position.Edits)
	return result
}

// A closed view has no live editor from which to derive a fingerprint later.
func (v *longDocument) closedSnapshot() session.DocumentView {
	result := v.snapshot()
	if result.Digest == "" {
		result.Digest = viewDigest(v.source)
	}
	return result
}

var titleDigestCalls atomic.Uint64

func (history *navHistoryState) titleDigest(title string) string {
	if history.headingKey == nil {
		return ""
	}
	key := history.headingKey()
	if len(key) == 0 {
		return ""
	}
	titleDigestCalls.Add(1)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(title))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func (panel *outlinePanel) headingFingerprint(history *navHistoryState, offset int) string {
	entries := panel.Entries
	idx := sort.Search(len(entries), func(i int) bool { return entries[i].Start > offset }) - 1
	if idx < 0 || entries[idx].Title == "" {
		return ""
	}
	hasKey := history != nil && history.headingKey != nil
	if panel.cachedHeadingValid && panel.cachedHeadingRev == panel.Revision && panel.cachedHeadingIdx == idx && panel.cachedHeadingHasKey == hasKey {
		return panel.cachedHeadingDigest
	}
	digest := ""
	unique := true
	for j := range entries {
		if idx != j && entries[j].Title == entries[idx].Title {
			unique = false
			break
		}
	}
	if unique && history != nil {
		digest = history.titleDigest(entries[idx].Title)
	}
	panel.cachedHeadingRev = panel.Revision
	panel.cachedHeadingIdx = idx
	panel.cachedHeadingDigest = digest
	panel.cachedHeadingHasKey = hasKey
	panel.cachedHeadingValid = true
	return digest
}

func (history *navHistoryState) headingFingerprint(entries []markdownview.Entry, offset int) string {
	idx := sort.Search(len(entries), func(i int) bool { return entries[i].Start > offset }) - 1
	if idx < 0 || entries[idx].Title == "" {
		return ""
	}
	for j := range entries {
		if idx != j && entries[j].Title == entries[idx].Title {
			return ""
		}
	}
	return history.titleDigest(entries[idx].Title)
}

func (history *navHistoryState) uniqueHeadingOffset(source, fingerprint string) int {
	if fingerprint == "" {
		return 0
	}
	matched := -1
	for _, entry := range markdownview.OutlineOf(source) {
		if history.titleDigest(entry.Title) == fingerprint {
			if matched >= 0 {
				return 0
			}
			matched = entry.Start
		}
	}
	return max(matched, 0)
}

// Rebase through accepted primitives, including Undo and Redo. A canceled
// composition leaves the committed source identical and produces no stop.
func (v *longDocument) trackChanges(panel *outlinePanel) {
	if v.editor == nil {
		return
	}
	_, marked := v.editor.Composition()
	if v.revision == v.editor.TrackEdits() && marked == v.marked {
		return
	}
	// Native input can commit one syllable and start the next preedit in the
	// same frame. The journal also includes tentative text; Unmark itself
	// doesn't advance it. Compare only committed bytes across these events.
	composition := marked || v.marked
	v.marked = marked
	var next string
	if v.document != nil && editoradapter.Native(v.document.Editor) == v.editor {
		next = v.document.CommittedText()
	} else {
		next = v.editor.CommittedString()
	}
	if next == v.source {
		v.revision = v.editor.TrackEdits()
		return
	}
	edits, revision, ok := v.editor.EditsSince(v.revision, nil)
	v.revision = revision
	if composition {
		edits = edits[:0]
		for _, patch := range command.Diff([]byte(v.source), []byte(next)) {
			edits = append(edits, text.Edit{Start: patch.Start, Removed: patch.End - patch.Start, Inserted: len(patch.Text)})
		}
		ok = true
	}
	if !ok || len(edits) == 0 {
		v.position.Edits = nil
		v.position.Folded = markdownview.MatchSectionFolds(v.source, next, v.position.Folded)
	} else {
		if len(edits) == 1 && panel != nil && panel.Source == v.source {
			edit := edits[0]
			if panel.ShiftBodyText(next, edit.Start, edit.Start+edit.Removed, edit.Start+edit.Inserted) {
				panel.peek = sectionPreview{}
			}
		}
		for _, edit := range edits {
			stops := v.position.Edits
			kept := stops[:0]
			for _, pos := range stops {
				if pos < edit.Start {
					kept = append(kept, pos)
				} else if pos > edit.Start+edit.Removed {
					kept = append(kept, pos+edit.Inserted-edit.Removed)
				}
			}
			if len(kept) >= session.MaxViewEdits {
				kept = kept[:session.MaxViewEdits-1]
			}
			v.position.Edits = slices.Insert(kept, 0, edit.Start+edit.Inserted)
			folds := v.position.Folded[:0]
			for _, pos := range v.position.Folded {
				if pos < edit.Start {
					folds = append(folds, pos)
				} else if pos >= edit.Start+edit.Removed {
					folds = append(folds, pos+edit.Inserted-edit.Removed)
				}
			}
			v.position.Folded = folds
		}
		unique := v.position.Edits[:0]
		var lines [session.MaxViewEdits]int
		for _, at := range v.position.Edits {
			if !validViewOffset(next, at) {
				continue
			}
			start := strings.LastIndexAny(next[:at], "\r\n") + 1
			if slices.Contains(lines[:len(unique)], start) {
				continue
			}
			lines[len(unique)] = start
			unique = append(unique, at)
		}
		v.position.Edits = unique
	}
	v.source = next
	v.changed = true
	v.position.Digest = ""
	v.position.Heading = ""
}

func (h *navHistoryState) rememberClosed(path string, position session.DocumentView) {
	if path == "" || position.Mode == "" || workspace.KindOf(path) != workspace.MarkdownKind {
		return
	}
	h.closed = slices.DeleteFunc(h.closed, func(v session.ClosedView) bool { return v.Path == path })
	h.closed = slices.Insert(h.closed, 0, session.ClosedView{Path: path, View: position})
	h.closed = h.closed[:min(len(h.closed), session.MaxClosedViews)]
}

func (h *navHistoryState) collectClosed(s *model) {
	for doc, v := range h.views {
		if !slices.Contains(s.session.Tabs, doc) {
			if !doc.Dirty() {
				h.rememberClosed(doc.Path, v.closedSnapshot())
			}
			delete(h.views, doc)
		}
	}
}

func (h *navHistoryState) rename(oldPath, newPath string) {
	for i := range h.entries {
		if workspace.HasPathPrefix(h.entries[i].path, oldPath) {
			h.entries[i].path = workspace.RebasePath(h.entries[i].path, oldPath, newPath)
		}
	}
	for i := range h.closed {
		if workspace.HasPathPrefix(h.closed[i].Path, oldPath) {
			h.closed[i].Path = workspace.RebasePath(h.closed[i].Path, oldPath, newPath)
		}
	}
}

func (h *navHistoryState) bind(d *session.Document, panel *outlinePanel) *longDocument {
	if d == nil || d.ReadOnly() || d.Kind != workspace.MarkdownKind {
		return nil
	}
	if h.views == nil {
		h.views = make(map[*session.Document]*longDocument)
	}
	if current := h.views[d]; current != nil && current.editor == editoradapter.Native(d.Editor) {
		if panel != nil && panel.documentID != d.ID {
			panel = nil
		}
		current.trackChanges(panel)
		return current
	}
	view := &longDocument{editor: editoradapter.Native(d.Editor), document: d, source: d.CommittedText(), revision: d.Editor.TrackEdits()}
	_, view.marked = d.Editor.Composition()
	saved := session.DocumentView{}
	// A new editor on a live tab has a new history owner. Only a closed
	// document or the explicit session restore path can supply its caret.
	if h.views[d] == nil && d.Path != "" {
		for i, v := range h.closed {
			if v.Path == d.Path {
				saved = v.View
				h.closed = slices.Delete(h.closed, i, i+1)
				break
			}
		}
	}
	h.views[d] = view
	view.restore(saved, h)
	return view
}

func (v *longDocument) restore(saved session.DocumentView, history *navHistoryState) {
	digest := viewDigest(v.source)
	if saved.Digest == "" {
		v.position.Digest = digest
		return
	}
	if saved.Digest != digest || !validViewOffset(v.source, saved.Offset) {
		// A byte coordinate is safe only for the exact source. For an
		// externally edited document, require one unambiguous heading.
		offset := history.uniqueHeadingOffset(v.source, saved.Heading)
		saved = session.DocumentView{Mode: saved.Mode, Offset: offset, Digest: digest}
		v.restoreAnchor = offset > 0
	}
	saved.Folded = slices.DeleteFunc(saved.Folded, func(at int) bool { return !validViewOffset(v.source, at) })
	saved.Edits = slices.DeleteFunc(saved.Edits, func(at int) bool { return !validViewOffset(v.source, at) })
	v.position = saved
	v.restoreCaret = true
	v.editor.MoveTo(v.editor.RuneIndex(saved.Offset), false)
}

func syncLongDocument(s *model) *longDocument {
	return s.navHistory.bind(s.session.Current(), &s.outlinePanel)
}

func captureLongDocument(s *model, d *session.Document) {
	if d == nil || d.Composing() || d == s.session.Current() && s.documentComposing(d) {
		return
	}
	view := s.navHistory.bind(d, &s.outlinePanel)
	if view == nil {
		return
	}
	pos := &view.position
	pos.Mode = longDocumentModes[s.mode]
	pos.PreviewScroll = max(0, s.previewScroll)
	if !view.restoreScroll {
		pos.SourceScroll = max(0, s.source.ScrollY())
	}
	pos.Offset = longDocumentCaret(s, d)
	panel := &s.outlinePanel
	if panel.documentID != d.ID || panel.Source != view.source {
		if parsed := s.preview.outlineDocument(d.ID, view.source, s.mode, &s.parsed); parsed != nil {
			panel.indexParsed(d.ID, view.source, parsed)
		} else if len(view.source) < editorcore.LargeDocumentStatsThreshold {
			panel.index(d.ID, view.source)
		}
	}
	if panel.documentID == d.ID && panel.Source == view.source {
		pos.Heading = panel.headingFingerprint(&s.navHistory, pos.Offset)
	}
}

func restoreLongDocument(s *model) {
	h := &s.navHistory
	h.collectClosed(s)
	view := syncLongDocument(s)
	if view == nil || !view.restoreCaret || view.position.Mode == "" {
		return
	}
	pos := &view.position
	// Reopening a document restores its saved mode. Switching between live
	// tabs follows the window's current Markdown mode.
	for mode, label := range longDocumentModes {
		if label == pos.Mode {
			s.mode = mode
			break
		}
	}
	s.previewScroll = pos.PreviewScroll
	view.restoreScroll = pos.SourceScroll > 0
	view.restoreCaret = false
	if view.restoreAnchor {
		if s.mode == editMode || s.mode == splitMode {
			s.viewport.PendingSourceAnchor = view.editor.RuneIndex(pos.Offset)
		}
		if s.mode != editMode {
			s.viewport.PendingAnchor = pos.Offset
		}
		view.restoreAnchor = false
	} else if s.mode == renderedMode && pos.Offset > 0 && pos.Offset == view.editor.ByteOffset(view.editor.Caret()) {
		// Rebuild an editable caret only for a representable location. Avoid
		// opening a syntax drawer on startup for a source-only coordinate.
		s.parseEditableMarkdown(view.source)
		s.restoreNativeViewSelection(s.session.Current())
		s.historyReveal = false
		s.viewport.PendingAnchor = -1
		s.previewScroll = pos.PreviewScroll
	}
}
