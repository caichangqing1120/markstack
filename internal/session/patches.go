package session

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/workspace"
)

// Patch replaces a half-open UTF-8 byte range in the original document.
// Text must already use Document.Newline(); it is never silently rewritten.
type Patch struct {
	Start, End int
	Text       string
}

var ErrNewlineMismatch = errors.New("replacement must use the document's newline")

func normalizedNewlines(value, newline string) string {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if newline == "\r\n" {
		value = strings.ReplaceAll(value, "\n", newline)
	}
	return value
}

func sourceBoundary(value string, offset int) bool {
	return offset >= 0 && offset <= len(value) &&
		(offset == len(value) || utf8.RuneStart(value[offset])) &&
		!(offset > 0 && offset < len(value) && value[offset-1] == '\r' && value[offset] == '\n')
}

// ApplyPatches submits ordered, disjoint patches as one native Undo unit.
// Before/after are directed rune ranges in the original/resulting source, as
// required by viva/text.Editor. Patch offsets remain original-source bytes.
// Validation completes before selection, composition or history can change.
func (document *Document) ApplyPatches(patches []Patch, before, after text.Range) error {
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if document.Composing() {
		return ErrCompositionPending
	}
	value := document.Text()
	if !utf8.ValidString(value) {
		return errors.New("invalid UTF-8 source")
	}
	count := document.Editor.RuneCount()
	if min(before.Start, before.End) < 0 || max(before.Start, before.End) > count {
		return errors.New("invalid source selection")
	}
	edits := make([]text.Replacement, 0, len(patches))
	previousStart, previousEnd, position, runes := -1, -1, 0, 0
	for index, patch := range patches {
		if patch.End < patch.Start || !sourceBoundary(value, patch.Start) || !sourceBoundary(value, patch.End) ||
			!utf8.ValidString(patch.Text) || patch.Start <= previousStart || patch.Start < previousEnd {
			return fmt.Errorf("invalid UTF-8 or overlapping patch at index %d", index)
		}
		if patch.Text != normalizedNewlines(patch.Text, document.Newline()) {
			return ErrNewlineMismatch
		}
		runes += utf8.RuneCountInString(value[position:patch.Start])
		end := runes + utf8.RuneCountInString(value[patch.Start:patch.End])
		edits = append(edits, text.Replacement{Range: text.Range{Start: runes, End: end}, Text: patch.Text})
		position, runes = patch.End, end
		previousStart, previousEnd = patch.Start, patch.End
	}
	options := text.ReplaceRangesOptions{AfterSelection: &after}
	if len(edits) == 0 && (min(after.Start, after.End) < 0 || max(after.Start, after.End) > count) {
		return errors.New("invalid final selection")
	}
	if err := document.Editor.ValidateReplaceRanges(edits, options); err != nil {
		return err
	}
	changed := false
	for _, patch := range patches {
		changed = changed || value[patch.Start:patch.End] != patch.Text
	}
	if !changed {
		return nil
	}
	document.rememberNativeSelection(before)
	document.Editor.BreakUndoGroup()
	document.Editor.SetSelection(before)
	if err := document.Editor.ReplaceRangesWith(edits, options); err != nil {
		return err
	}
	document.Editor.BreakUndoGroup()
	document.rememberNativeSelection(after)
	return nil
}
