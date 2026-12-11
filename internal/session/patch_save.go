package session

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/workspace"
)

// ApplyPatchesAndSave writes a validated changeset before committing its exact
// native ranges. A failed write leaves selection and Undo/Redo untouched.
func (session *Session) ApplyPatchesAndSave(index int, patches []Patch, before, after text.Range) error {
	if index < 0 || index >= len(session.Tabs) {
		return errors.New("document is not open")
	}
	document := session.Tabs[index]
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if session.hasPendingComposition(document) {
		return ErrCompositionPending
	}
	if document.Path == "" {
		return ErrPathRequired
	}
	if document.recoveryConflict {
		return workspace.ErrConflict
	}
	raw, err := document.EncodeCurrent()
	if err != nil {
		return err
	}
	value := document.Editor.CommittedString()
	edits := make([]text.Replacement, 0, len(patches))
	encodedPatches := make([]workspace.TextPatch, 0, len(patches))
	previousStart, previousEnd := -1, -1
	var nextText strings.Builder
	at := 0
	for _, patch := range patches {
		if patch.End < patch.Start || !sourceBoundary(value, patch.Start) || !sourceBoundary(value, patch.End) || !utf8.ValidString(patch.Text) || patch.Start <= previousStart || patch.Start < previousEnd {
			return errors.New("invalid UTF-8 or overlapping patch")
		}
		if patch.Text != normalizedNewlines(patch.Text, document.Newline()) {
			return ErrNewlineMismatch
		}
		trimmed := trimSavedPatch(value, patch)
		if trimmed.Start != trimmed.End || trimmed.Text != "" {
			edits = append(edits, text.Replacement{Range: text.Range{Start: document.Editor.RuneIndex(trimmed.Start), End: document.Editor.RuneIndex(trimmed.End)}, Text: trimmed.Text})
			encodedPatches = append(encodedPatches, workspace.TextPatch{Start: trimmed.Start, End: trimmed.End, Text: trimmed.Text})
		}
		nextText.WriteString(value[at:patch.Start])
		nextText.WriteString(patch.Text)
		at = patch.End
		previousStart, previousEnd = patch.Start, patch.End
	}
	nextText.WriteString(value[at:])
	options := text.ReplaceRangesOptions{AfterSelection: &after, RequireUndo: true}
	if min(before.Start, before.End) < 0 || max(before.Start, before.End) > document.Editor.RuneCount() {
		return errors.New("invalid source selection")
	}
	if err := document.Editor.ValidateReplaceRanges(edits, options); err != nil {
		return err
	}
	var encoded []byte
	if document.Encoding() == workspace.EncodingUTF8 {
		encoded, err = workspace.EncodeText(nextText.String(), document.Encoding(), document.HasBOM())
	} else {
		snapshot := workspace.Snapshot{Bytes: raw, Text: value, Encoding: document.Encoding(), BOM: document.HasBOM()}
		encoded, err = snapshot.EncodePatches(encodedPatches)
	}
	if err != nil {
		return err
	}
	if len(encoded) > workspace.MaxDocumentSize || nextText.Len() > workspace.MaxDocumentSize {
		return workspace.ErrDocumentTooLarge
	}
	next, err := workspace.Write(document.snapshot, encoded)
	if err != nil {
		return err
	}
	// Validation and commit share the UI turn; disk I/O cannot mutate the editor.
	document.rememberNativeSelection(before, true)
	document.Editor.BreakUndoGroup()
	document.Editor.SetSelection(before)
	if err := document.Editor.ReplaceRangesWith(edits, options); err != nil {
		return err
	}
	document.Editor.BreakUndoGroup()
	document.rememberNativeSelection(after, false)
	session.finishSave(document, next, document.Path)
	return nil
}

// Changesets can supply a complete replacement for a one-character change.
// Keep equal edges out of native Undo storage and the raw-byte replacement.
func trimSavedPatch(value string, patch Patch) Patch {
	old := value[patch.Start:patch.End]
	start, oldEnd, newEnd := 0, len(old), len(patch.Text)
	for start < oldEnd && start < newEnd && old[start] == patch.Text[start] {
		start++
	}
	for start > 0 && (!sourceBoundary(value, patch.Start+start) || !sourceBoundary(patch.Text, start)) {
		start--
	}
	for oldEnd > start && newEnd > start && old[oldEnd-1] == patch.Text[newEnd-1] {
		oldEnd--
		newEnd--
	}
	for oldEnd < len(old) && (!sourceBoundary(value, patch.Start+oldEnd) || !sourceBoundary(patch.Text, newEnd)) {
		oldEnd++
		newEnd++
	}
	return Patch{Start: patch.Start + start, End: patch.Start + oldEnd, Text: patch.Text[start:newEnd]}
}
