package session

import (
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
	"slices"
	"strings"
	"unicode/utf8"
)

// ViewJournal follows committed edits, independent of the native presentation.
// The editor instance owns its revisions, including Undo and Redo.
type ViewJournal struct {
	editor   Editor
	revision uint64
	marked   bool
}

func NewViewJournal(e Editor) ViewJournal {
	_, marked := e.Composition()
	return ViewJournal{editor: e, revision: e.TrackEdits(), marked: marked}
}
func ValidViewOffset(source string, offset int) bool {
	return offset >= 0 && offset <= len(source) && (offset == len(source) || utf8.RuneStart(source[offset]))
}

// Advance returns the new committed text and a single edit when an outline
// can be updated incrementally. A zero edit signals no such proven change.
func (j *ViewJournal) Advance(doc *Document, before string, pos *DocumentView) (string, Edit) {
	e := j.editor
	if e == nil {
		return before, Edit{}
	}
	_, marked := e.Composition()
	if j.revision == e.TrackEdits() && marked == j.marked {
		return before, Edit{}
	}
	// An IME can commit one syllable and begin another in the same frame.
	// Unmark does not advance the journal. Track committed bytes only.
	composition := marked || j.marked
	j.marked = marked
	var next string
	if doc != nil && doc.Editor == e {
		next = doc.CommittedText()
	} else {
		next = e.CommittedString()
	}
	if next == before {
		j.revision = e.TrackEdits()
		return before, Edit{}
	}
	edits, revision, ok := e.EditsSince(j.revision, nil)
	j.revision = revision
	if composition {
		edits = edits[:0]
		for _, patch := range command.Diff([]byte(before), []byte(next)) {
			edits = append(edits, Edit{Start: patch.Start, Removed: patch.End - patch.Start, Inserted: len(patch.Text)})
		}
		ok = true
	}
	var single Edit
	if !ok || len(edits) == 0 {
		pos.Edits = nil
		pos.Folded = markdownview.MatchSectionFolds(before, next, pos.Folded)
	} else {
		if len(edits) == 1 {
			single = edits[0]
		}
		for _, edit := range edits {
			stops := pos.Edits
			kept := stops[:0]
			for _, pos := range stops {
				if pos < edit.Start {
					kept = append(kept, pos)
				} else if pos > edit.Start+edit.Removed {
					kept = append(kept, pos+edit.Inserted-edit.Removed)
				}
			}
			if len(kept) >= MaxViewEdits {
				kept = kept[:MaxViewEdits-1]
			}
			pos.Edits = slices.Insert(kept, 0, edit.Start+edit.Inserted)
			folds := pos.Folded[:0]
			for _, pos := range pos.Folded {
				if pos < edit.Start {
					folds = append(folds, pos)
				} else if pos >= edit.Start+edit.Removed {
					folds = append(folds, pos+edit.Inserted-edit.Removed)
				}
			}
			pos.Folded = folds
		}
		unique := pos.Edits[:0]
		var lines [MaxViewEdits]int
		for _, at := range pos.Edits {
			if !ValidViewOffset(next, at) {
				continue
			}
			start := strings.LastIndexAny(next[:at], "\r\n") + 1
			if slices.Contains(lines[:len(unique)], start) {
				continue
			}
			lines[len(unique)] = start
			unique = append(unique, at)
		}
		pos.Edits = unique
	}

	pos.Digest, pos.Heading = "", ""
	return next, single
}
