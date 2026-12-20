package session

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
	"markstack/internal/workspace"
)

// Patch replaces a half-open UTF-8 byte range in the original document.
// Text must already use Document.Newline(); it is never silently rewritten.
type Patch struct {
	Start, End int
	Text       string
}

var ErrNewlineMismatch = editing.ErrNewlineMismatch

// ApplySourceSliceEdits preserves proven raw source bytes (including mixed line
// endings) while keeping new text under the ordinary newline contract. The
// in-memory baseline is checked before changing native selection or history;
// Save continues to own the existing on-disk revision/conflict gate.
func (document *Document) ApplySourceSliceEdits(expectedSource string, edits []editing.SourceSliceEdit, before, after text.Range) error {
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if document.Kind != workspace.MarkdownKind {
		return errors.New("source-slice edits require a Markdown document")
	}
	if document.Composing() {
		return ErrCompositionPending
	}
	value := document.Text()
	if expectedSource != value {
		return errors.New("source changed since the edit was prepared")
	}
	next, err := editing.MaterializeSourceSliceEdits(value, edits, document.Newline(), workspace.MaxDocumentSize)
	if errors.Is(err, editing.ErrSourceTooLarge) {
		return workspace.ErrDocumentTooLarge
	}
	if err != nil {
		return err
	}
	if !document.FitsSavedSize(len(next)) {
		return workspace.ErrDocumentTooLarge
	}
	patches := make([]Patch, 0, len(edits))
	delta := 0
	for _, edit := range edits {
		size := 0
		for _, fragment := range edit.Fragments {
			size += fragment.End - fragment.Start + len(fragment.Suffix)
		}
		start := edit.Start + delta
		patches = append(patches, Patch{Start: edit.Start, End: edit.End, Text: next[start : start+size]})
		delta += size - (edit.End - edit.Start)
	}
	return document.applyEncodedSourceSliceEdits(value, edits, func() error {
		return document.applyNativeBytePatches(value, patches, before, after)
	})
}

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
	for _, patch := range patches {
		if patch.Text != normalizedNewlines(patch.Text, document.Newline()) {
			return ErrNewlineMismatch
		}
	}
	return document.applyNativeBytePatches(value, patches, before, after)
}

// Both entry points have established their replacement provenance/newline
// policy. Native range validation, no-op handling and the single Undo commit
// stay identical to ordinary source patches.
func (document *Document) applyNativeBytePatches(value string, patches []Patch, before, after text.Range) error {
	count := document.Editor.RuneCount()
	if min(before.Start, before.End) < 0 || max(before.Start, before.End) > count {
		return errors.New("invalid source selection")
	}
	edits := make([]text.Replacement, 0, len(patches))
	previousStart, previousEnd := -1, -1
	for index, patch := range patches {
		if patch.End < patch.Start || !sourceBoundary(value, patch.Start) || !sourceBoundary(value, patch.End) ||
			!utf8.ValidString(patch.Text) || patch.Start <= previousStart || patch.Start < previousEnd {
			return fmt.Errorf("invalid UTF-8 or overlapping patch at index %d", index)
		}
		edits = append(edits, text.Replacement{Range: text.Range{Start: document.Editor.RuneIndex(patch.Start), End: document.Editor.RuneIndex(patch.End)}, Text: patch.Text})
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
	document.rememberNativeSelection(before, true)
	document.Editor.BreakUndoGroup()
	document.Editor.SetSelection(before)
	if err := document.Editor.ReplaceRangesWith(edits, options); err != nil {
		return err
	}
	document.Editor.BreakUndoGroup()
	document.rememberNativeSelection(after, false)
	return nil
}

// ApplyTypingPatch is the single-range native typing counterpart of
// ApplyPatches. It preserves native insertion/deletion coalescing. Structural
// commands and paste continue to use atomic ApplyPatches transactions.
func (document *Document) ApplyTypingPatch(patch Patch, command ...TypingOperation) error {
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if document.Composing() {
		return ErrCompositionPending
	}
	source := document.Text()
	if patch.End < patch.Start || !sourceBoundary(source, patch.Start) || !sourceBoundary(source, patch.End) || !utf8.ValidString(patch.Text) {
		return errors.New("invalid typing patch")
	}
	if patch.Text != normalizedNewlines(patch.Text, document.Newline()) {
		return ErrNewlineMismatch
	}
	if source[patch.Start:patch.End] == patch.Text {
		return nil
	}
	before := text.Range{Start: document.Editor.RuneIndex(patch.Start), End: document.Editor.RuneIndex(patch.End)}
	deletion := TypingInsert
	if len(command) > 0 && patch.Text == "" {
		deletion = command[0]
	}
	caret := before.Start
	if deletion == TypingBackspace {
		caret = before.End
	}
	if deletion == TypingBackspace || deletion == TypingDelete {
		expected := text.Range{Start: caret, End: caret}
		// Only a single native grapheme can use deletion coalescing.
		if text.NextGraphemeBoundary(source, patch.Start) == patch.End {
			document.rememberNativeSelection(expected, true)
			if document.Editor.Selection() != expected {
				document.Editor.SetSelection(expected)
			}
			if deletion == TypingBackspace {
				document.Editor.DeleteBackward()
			} else {
				document.Editor.DeleteForward()
			}
		} else {
			document.rememberNativeSelection(before, true)
			document.Editor.SetSelection(before)
			document.Editor.Insert(patch.Text)
		}
	} else {
		document.rememberNativeSelection(before, true)
		if document.Editor.Selection() != before || document.Editor.Caret() != before.End {
			document.Editor.SetSelection(before)
		}
		document.Editor.Insert(patch.Text)
	}
	document.recordTypingText(source, patch)
	document.rememberNativeSelection(directedNativeSelection(document.Editor), false)
	return nil
}
func directedNativeSelection(editor *text.Editor) text.Range {
	r := editor.Selection()
	if editor.Caret() == r.Start {
		r.Start, r.End = r.End, r.Start
	}
	return r
}

// TypingOperation selects native typing/deletion coalescing without a UI dependency.
type TypingOperation uint8

const (
	TypingInsert TypingOperation = iota
	TypingBackspace
	TypingDelete
)
