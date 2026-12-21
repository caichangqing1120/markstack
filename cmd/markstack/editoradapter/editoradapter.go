package editoradapter

import (
	"errors"

	"github.com/vivaui/viva/text"

	"markstack/internal/session"
)

// docEditor adapts the native Viva text editor to the pure session.Editor
// contract so internal/session never imports a GUI text implementation.
type docEditor struct {
	*text.Editor
}

func New(initial string) session.Editor {
	return &docEditor{Editor: text.NewEditor(initial)}
}

// Wrap adapts an existing native editor.
func Wrap(editor *text.Editor) session.Editor {
	if editor == nil {
		return nil
	}
	return &docEditor{Editor: editor}
}

func init() {
	session.SetEditorFactory(New)
}

// Native returns the underlying native editor for callers that need the
// Viva-specific surface (for example app.TextEvent.Apply). It returns nil for
// a nil or foreign editor.
func Native(editor session.Editor) *text.Editor {
	if editor == nil {
		return nil
	}
	if adapter, ok := editor.(*docEditor); ok {
		return adapter.Editor
	}
	return nil
}

func (e *docEditor) Selection() session.Range {
	return session.Range(e.Editor.Selection())
}

func (e *docEditor) SetSelection(selection session.Range) {
	e.Editor.SetSelection(text.Range(selection))
}

func (e *docEditor) Composition() (session.Range, bool) {
	composition, ok := e.Editor.Composition()
	return session.Range(composition), ok
}

func (e *docEditor) SetMarkedText(value string, selected session.Range) {
	e.Editor.SetMarkedText(value, text.Range(selected))
}

func (e *docEditor) ReplaceRange(target session.Range, value string) {
	e.Editor.ReplaceRange(text.Range(target), value)
}

func (e *docEditor) ApplyComposition(event session.CompositionEvent) bool {
	return e.Editor.ApplyComposition(text.CompositionEvent{
		Phase:               text.CompositionPhase(event.Phase),
		Text:                event.Text,
		Selected:            text.Range(event.Selected),
		Replacement:         text.Range(event.Replacement),
		HasReplacement:      event.HasReplacement,
		ReplacementUTF16:    text.UTF16Range{Start: event.ReplacementUTF16.Start, Length: event.ReplacementUTF16.Length},
		HasReplacementUTF16: event.HasReplacementUTF16,
	})
}

func (e *docEditor) ReplaceRangesWith(edits []session.Replacement, options session.ReplaceRangesOptions) error {
	return mapEditorError(e.Editor.ReplaceRangesWith(toTextReplacements(edits), toTextReplaceOptions(options)))
}

func (e *docEditor) ValidateReplaceRanges(edits []session.Replacement, options session.ReplaceRangesOptions) error {
	return mapEditorError(e.Editor.ValidateReplaceRanges(toTextReplacements(edits), toTextReplaceOptions(options)))
}

func (e *docEditor) TrackHistory() (session.HistoryCursor, int, bool) {
	cursor, size, ok := e.Editor.TrackHistory()
	return wrapHistoryCursor(cursor), size, ok
}

func (e *docEditor) HistorySince(cursor session.HistoryCursor) ([]session.HistoryFrame, session.HistoryCursor, bool) {
	native := text.HistoryCursor{}
	if value, ok := cursor.Value().(text.HistoryCursor); ok {
		native = value
	}
	frames, next, ok := e.Editor.HistorySince(native)
	if !ok {
		return nil, wrapHistoryCursor(next), false
	}
	out := make([]session.HistoryFrame, len(frames))
	for i, frame := range frames {
		steps := make([]session.HistoryStep, len(frame.Steps))
		for j, step := range frame.Steps {
			steps[j] = session.HistoryStep{
				Operation:   session.HistoryOperation(step.Operation),
				Primitive:   session.HistoryPrimitive(step.Primitive),
				Position:    step.Position,
				Length:      step.Length,
				BeforeBytes: step.BeforeBytes,
				AfterBytes:  step.AfterBytes,
				Context: session.HistoryContext{
					Current:      step.Context.Current,
					Save:         step.Context.Save,
					Detach:       step.Context.Detach,
					RetainedFrom: step.Context.RetainedFrom,
					RetainedTo:   step.Context.RetainedTo,
					Collecting:   step.Context.Collecting,
				},
			}
		}
		out[i] = session.HistoryFrame{
			From:        wrapHistoryCursor(frame.From),
			To:          wrapHistoryCursor(frame.To),
			BeforeBytes: frame.BeforeBytes,
			AfterBytes:  frame.AfterBytes,
			Steps:       steps,
		}
	}
	return out, wrapHistoryCursor(next), true
}

func (e *docEditor) EditsSince(cursor uint64, dst []session.Edit) ([]session.Edit, uint64, bool) {
	var nativeDst []text.Edit
	if cap(dst) > 0 {
		nativeDst = make([]text.Edit, 0, cap(dst))
	}
	edits, next, ok := e.Editor.EditsSince(cursor, nativeDst)
	out := make([]session.Edit, len(edits))
	for i, edit := range edits {
		out[i] = session.Edit(edit)
	}
	return out, next, ok
}

func wrapHistoryCursor(cursor text.HistoryCursor) session.HistoryCursor {
	if cursor == (text.HistoryCursor{}) {
		return session.HistoryCursor{}
	}
	return session.HistoryCursorOf(cursor)
}

func toTextReplacements(edits []session.Replacement) []text.Replacement {
	if edits == nil {
		return nil
	}
	out := make([]text.Replacement, len(edits))
	for i, edit := range edits {
		out[i] = text.Replacement{Range: text.Range(edit.Range), Text: edit.Text}
	}
	return out
}

func toTextReplaceOptions(options session.ReplaceRangesOptions) text.ReplaceRangesOptions {
	out := text.ReplaceRangesOptions{
		Forward:        options.Forward,
		AfterUndoValue: options.AfterUndoValue,
		ApplyUnchanged: options.ApplyUnchanged,
		RequireUndo:    options.RequireUndo,
	}
	if options.AfterSelection != nil {
		selection := text.Range(*options.AfterSelection)
		out.AfterSelection = &selection
	}
	return out
}

func mapEditorError(err error) error {
	if err != nil && errors.Is(err, text.ErrUndoBudget) {
		return session.ErrUndoBudget
	}
	return err
}
