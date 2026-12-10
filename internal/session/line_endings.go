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
		if !document.initLineEndingHistory(beforeChoice) {
			return false, ErrLineEndingHistoryUnavailable
		}
	} else if !document.syncLineEndingHistory() {
		return false, ErrLineEndingHistoryUnavailable
	}
	before := directedNativeSelection(document.Editor)
	after := text.Range{Start: convertedLineEndingPosition(before.Start, edits), End: convertedLineEndingPosition(before.End, edits)}
	options := text.ReplaceRangesOptions{AfterSelection: &after, RequireUndo: true}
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
	if err := document.SyncEncoding(); err != nil {
		return true, err
	}
	if !document.rememberLineEndingConversion(beforeChoice, newline) {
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

type lineEndingChange struct{ before, after string }

// Only the insertion choice is retained here. Text, source bytes and Undo
// continue to belong to the document and its one native editor.
type lineEndingJournal struct {
	editor   *text.Editor
	cursor   text.HistoryCursor
	boundary int
	current  string
	changes  map[int]lineEndingChange
}

func (document *Document) savedNewline() string {
	if document.snapshot.Newline == "\r\n" {
		return "\r\n"
	}
	return "\n"
}

func (document *Document) initLineEndingHistory(newline string) bool {
	cursor, _, ok := document.Editor.TrackHistory()
	document.lineEndings = lineEndingJournal{editor: document.Editor, cursor: cursor, current: newline}
	return ok && document.syncLineEndingHistory()
}

func (document *Document) syncLineEndingHistory() bool {
	j := &document.lineEndings
	if j.editor == nil || document.Composing() {
		return false
	}
	if j.editor != document.Editor {
		return document.initLineEndingHistory(document.savedNewline())
	}
	frames, cursor, ok := document.Editor.HistorySince(j.cursor)
	if !ok {
		if fresh, _, available := document.Editor.TrackHistory(); available && fresh != j.cursor {
			choice := j.current
			return document.initLineEndingHistory(choice)
		}
		// As with view-selection metadata, an expired native producer cannot
		// prove replay. Keep the last choice, and refuse another conversion.
		return false
	}
	for _, frame := range frames {
		for _, step := range frame.Steps {
			switch step.Operation {
			case text.HistoryForward:
				j.boundary = step.Context.Current
				for boundary := range j.changes {
					if boundary >= j.boundary {
						delete(j.changes, boundary)
					}
				}
			case text.HistoryUndo:
				if change, exists := j.changes[step.Context.Current]; exists {
					j.current = change.before
				}
				j.boundary = step.Context.Current - 1
			case text.HistoryRedo:
				j.boundary = step.Context.Current + 1
				if change, exists := j.changes[j.boundary]; exists {
					j.current = change.after
				}
			case text.HistorySave:
				j.boundary = step.Context.Current
			}
		}
	}
	j.cursor = cursor
	return true
}

func (document *Document) rememberLineEndingConversion(before, after string) bool {
	if !document.syncLineEndingHistory() {
		return false
	}
	j := &document.lineEndings
	if j.changes == nil {
		j.changes = make(map[int]lineEndingChange)
	}
	j.changes[j.boundary] = lineEndingChange{before: before, after: after}
	j.current = after
	return true
}
