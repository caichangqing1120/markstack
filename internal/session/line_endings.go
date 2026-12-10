package session

import (
	"errors"

	"github.com/vivaui/viva/text"
	"markstack/internal/workspace"
)

var ErrLineEndingHistoryUnavailable = errors.New("native history is unavailable for an undoable line-ending conversion")

// ConvertLineEndings changes only actual CR/LF intervals in one retained native
// Undo action. No EOL, or EOLs already using the target, is a true no-op: it does
// not change the insertion choice or create metadata-only Undo history.
func (document *Document) ConvertLineEndings(newline string) (bool, error) {
	if newline != "\n" && newline != "\r\n" {
		return false, errors.New("line ending must be LF or CRLF")
	}
	if document.ReadOnly() {
		return false, workspace.ErrReadOnlyPreview
	}
	if document.Composing() {
		return false, ErrCompositionPending
	}
	value := document.Editor.CommittedString()
	var edits []text.Replacement
	delta := 0
	for at := 0; at < len(value); {
		start, end := at, at+1
		switch value[at] {
		case '\r':
			if end < len(value) && value[end] == '\n' {
				end++
			}
		case '\n':
		default:
			at++
			continue
		}
		if value[start:end] != newline {
			edits = append(edits, text.Replacement{Range: text.Range{Start: document.Editor.RuneIndex(start), End: document.Editor.RuneIndex(end)}, Text: newline})
			delta += len(newline) - (end - start)
		}
		at = end
	}
	if len(edits) == 0 {
		return false, nil
	}
	if err := document.SyncEncoding(); err != nil {
		return false, err
	}
	beforeChoice := document.Newline()
	if document.lineEndings.editor == nil {
		if !document.trackLineEndingHistory() {
			return false, ErrLineEndingHistoryUnavailable
		}
	} else if !document.syncLineEndingHistory() {
		return false, ErrLineEndingHistoryUnavailable
	}
	before := directedNativeSelection(document.Editor)
	after := text.Range{Start: convertedLineEndingPosition(before.Start, edits), End: convertedLineEndingPosition(before.End, edits)}
	afterChoice := lineEndingUndoValue(newline)
	options := text.ReplaceRangesOptions{AfterSelection: &after, AfterUndoValue: &afterChoice, RequireUndo: true}
	if err := document.Editor.ValidateReplaceRanges(edits, options); err != nil {
		return false, err
	}
	if len(value)+delta > workspace.MaxDocumentSize {
		return false, workspace.ErrDocumentTooLarge
	}
	rawSize, width := len(value), 1
	if document.Encoding() == workspace.EncodingUTF8 {
		if document.HasBOM() {
			rawSize += 3
		}
	} else {
		var err error
		rawSize, err = document.encoding.source.EncodedSize(value)
		if err != nil {
			return false, err
		}
		if document.Encoding() == workspace.EncodingUTF16LE || document.Encoding() == workspace.EncodingUTF16BE {
			width = 2
		}
	}
	if rawSize+delta*width > workspace.MaxDocumentSize {
		return false, workspace.ErrDocumentTooLarge
	}
	document.rememberNativeSelection(before, true)
	document.Editor.BreakUndoGroup()
	if err := document.Editor.ReplaceRangesWith(edits, options); err != nil {
		return false, err
	}
	document.Editor.BreakUndoGroup()
	if document.lineEndings.baseline == "" {
		document.lineEndings.baseline = beforeChoice
	}
	if err := document.SyncEncoding(); err != nil {
		return true, err
	}
	if !document.syncLineEndingHistory() {
		return true, ErrLineEndingHistoryUnavailable
	}
	document.rememberNativeSelection(after, false)
	return true, nil
}

func convertedLineEndingPosition(position int, edits []text.Replacement) int {
	shift := 0
	for _, edit := range edits {
		if position <= edit.Range.Start {
			break
		}
		if position < edit.Range.End {
			return edit.Range.Start + shift + len(edit.Text)
		}
		shift += len(edit.Text) - (edit.Range.End - edit.Range.Start)
	}
	return position + shift
}

// Zero keeps the ordinary saved-document policy until the first explicit
// conversion. Its frozen baseline then gives that first native Undo a stable
// choice even after Save updates the disk snapshot.
type lineEndingJournal struct {
	editor   *text.Editor
	current  string
	baseline string
}

func (document *Document) savedNewline() string {
	if document.snapshot.Newline == "\r\n" {
		return "\r\n"
	}
	return "\n"
}

func lineEndingUndoValue(newline string) uint64 {
	if newline == "\r\n" {
		return 2
	}
	return 1
}

// trackLineEndingHistory runs before the first edit and leaves the saved policy
// live until an explicit conversion. Reusing it after ClearHistory preserves
// the native current value instead of rebasing it onto the saved snapshot.
func (document *Document) trackLineEndingHistory() bool {
	if document.lineEndings.editor == document.Editor {
		return document.syncLineEndingHistory()
	}
	if _, enabled := document.Editor.UndoValue(); !enabled && !document.Editor.TrackUndoValue(0) {
		return false
	}
	document.lineEndings = lineEndingJournal{editor: document.Editor, current: document.savedNewline()}
	return document.syncLineEndingHistory()
}

// initLineEndingHistory restores an explicit recovery choice before editing.
func (document *Document) initLineEndingHistory(newline string) bool {
	if !document.Editor.TrackUndoValue(lineEndingUndoValue(newline)) {
		return false
	}
	document.lineEndings = lineEndingJournal{editor: document.Editor, current: newline, baseline: document.savedNewline()}
	return document.syncLineEndingHistory()
}

func (document *Document) syncLineEndingHistory() bool {
	j := &document.lineEndings
	if j.editor == nil || document.Composing() {
		return false
	}
	if j.editor != document.Editor {
		return document.trackLineEndingHistory()
	}
	choice, ok := document.Editor.UndoValue()
	if !ok {
		return false
	}
	switch choice {
	case 0:
		j.current = j.baseline
		if j.current == "" {
			j.current = document.savedNewline()
		}
	case 1:
		j.current = "\n"
	case 2:
		j.current = "\r\n"
	default:
		return false
	}
	return true
}
