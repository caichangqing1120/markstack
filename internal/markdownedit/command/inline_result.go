package command

import (
	"markstack/internal/markdownedit"
)

// The command layer can format valid source that the legacy visible-text
// surface cannot continue editing. Keep those editor surfaces protected until
// their source projection/history handoff is verified.
func ValidateInlineResult(r Result) Result {
	if r.Err != nil || r.Snapshot == nil {
		return r
	}
	for _, b := range r.Snapshot.Blocks {
		if r.Sel.Head >= b.Start && r.Sel.Head <= b.End && b.Kind != markdownedit.Paragraph && !b.Editable {
			r.Patches = nil
			r.Err = ErrInlineBoundary
			return r
		}
	}
	return r
}

// KeepsVisible verifies edits that should change only markup. It rejects
// literalized line breaks and format delimiters in mapped headings.
func (r Result) KeepsVisible(before markdownedit.Block) bool {
	if r.Err != nil || r.Snapshot == nil || len(r.Patches) == 0 {
		return false
	}
	for _, b := range r.Snapshot.Blocks {
		if b.Kind == before.Kind && b.Start == before.Start {
			return b.Editable && b.Visible == before.Visible
		}
	}
	return false
}
