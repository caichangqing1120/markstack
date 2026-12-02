package session

import (
	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
)

const viewSelectionLimit = 256

type viewSelectionEntry struct {
	revision  int
	selection editing.Selection
}

// This is view metadata, not an Undo stack: only the native editor changes
// source/history. A document owns its own (documentID, history boundary) ring.
// No entry retains source strings, ASTs or text replacement payloads.
type viewSelectionJournal struct {
	editor   *text.Editor
	cursor   text.HistoryCursor
	revision int
	entries  []viewSelectionEntry
}

func (document *Document) initViewHistory() {
	document.viewHistory = viewSelectionJournal{editor: document.Editor}
	cursor, _, ok := document.Editor.TrackHistory()
	if ok {
		document.viewHistory.cursor = cursor
	}
}

func (document *Document) syncViewHistory() bool {
	j := &document.viewHistory
	if j.editor != document.Editor {
		document.initViewHistory()
	}
	if j.cursor == (text.HistoryCursor{}) {
		return false
	}
	frames, cursor, ok := document.Editor.HistorySince(j.cursor)
	if !ok {
		// ClearHistory may start a fresh native generation. Expired/unprovable
		// producers fail closed: never restore a selection from another history.
		document.initViewHistory()
		return document.viewHistory.cursor != (text.HistoryCursor{})
	}
	j.cursor = cursor
	for _, frame := range frames {
		for _, step := range frame.Steps {
			switch step.Operation {
			case text.HistoryForward:
				j.revision = step.Context.Current
				kept := j.entries[:0]
				for _, entry := range j.entries {
					if entry.revision < j.revision {
						kept = append(kept, entry)
					}
				}
				j.entries = kept
			case text.HistoryUndo:
				j.revision = step.Context.Current - 1
			case text.HistoryRedo:
				j.revision = step.Context.Current + 1
			case text.HistorySave:
				j.revision = step.Context.Current
			}
		}
	}
	return true
}

// RememberViewSelection attaches source/card/gap metadata to the current
// native history boundary. Engines may call it before/after ApplyPatches to
// enrich the default source selection. It never moves a caret or edits text.
func (document *Document) RememberViewSelection(selection editing.Selection) bool {
	if document.Composing() || selection.Validate(document.Text()) != nil || !document.syncViewHistory() {
		return false
	}
	document.storeViewSelection(selection)
	return true
}

func (document *Document) storeViewSelection(selection editing.Selection) {
	j := &document.viewHistory
	for i := range j.entries {
		if j.entries[i].revision == j.revision {
			j.entries[i].selection = selection
			return
		}
	}
	if len(j.entries) == viewSelectionLimit {
		copy(j.entries, j.entries[1:])
		j.entries = j.entries[:viewSelectionLimit-1]
	}
	j.entries = append(j.entries, viewSelectionEntry{j.revision, selection})
}

// ViewSelection reads metadata after any native Undo/Redo, including operations
// performed by the source/split view. Missing/expired metadata returns false;
// the caller falls back to the editor's own source selection.
func (document *Document) ViewSelection() (editing.Selection, bool) {
	if document.Composing() || !document.syncViewHistory() {
		return editing.Selection{}, false
	}
	j := &document.viewHistory
	for i := len(j.entries) - 1; i >= 0; i-- {
		if j.entries[i].revision == j.revision {
			return j.entries[i].selection, true
		}
	}
	return editing.Selection{}, false
}

func (document *Document) rememberNativeSelection(selection text.Range) {
	s := editing.TextSelection(document.Editor.ByteOffset(selection.Start), document.Editor.ByteOffset(selection.End))
	previous, ok := document.ViewSelection()
	if ok && previous.Anchor == s.Anchor && previous.Head == s.Head {
		return
	}
	if document.syncViewHistory() {
		document.storeViewSelection(s)
	}
}
