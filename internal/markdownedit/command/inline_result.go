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
