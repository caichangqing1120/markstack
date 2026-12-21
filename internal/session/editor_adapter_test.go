package session

import (
	"errors"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
)

func sessionKeyEvent(event gfx.KeyEvent) keybindings.KeyEvent {
	return keybindings.KeyEvent{Key: uint16(event.Key), Modifiers: uint8(event.Modifiers), Text: event.Text, Release: event.Release}
}

// testEditor adapts the native Viva text editor to the pure Editor
// contract so internal/session never imports a GUI text implementation.
type testEditor struct {
	*text.Editor
}

func newTestEditor(initial string) *testEditor {
	return &testEditor{Editor: text.NewEditor(initial)}
}

func init() {
	SetEditorFactory(func(initial string) Editor { return newTestEditor(initial) })
}

// nativeEditor returns the underlying native editor for callers that need the
// Viva-specific surface (for example app.TextEvent.Apply). It returns nil for
// a nil or foreign editor.
func nativeEditor(editor Editor) *text.Editor {
	if editor == nil {
		return nil
	}
	if adapter, ok := editor.(*testEditor); ok {
		return adapter.Editor
	}
	return nil
}

func (e *testEditor) Selection() Range {
	return Range(e.Editor.Selection())
}

func (e *testEditor) SetSelection(selection Range) {
	e.Editor.SetSelection(text.Range(selection))
}

func (e *testEditor) Composition() (Range, bool) {
	composition, ok := e.Editor.Composition()
	return Range(composition), ok
}

func (e *testEditor) SetMarkedText(value string, selected Range) {
	e.Editor.SetMarkedText(value, text.Range(selected))
}

func (e *testEditor) ReplaceRange(target Range, value string) {
	e.Editor.ReplaceRange(text.Range(target), value)
}

func (e *testEditor) ApplyComposition(event CompositionEvent) bool {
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

func (e *testEditor) ReplaceRangesWith(edits []Replacement, options ReplaceRangesOptions) error {
	return mapEditorError(e.Editor.ReplaceRangesWith(toTextReplacements(edits), toTextReplaceOptions(options)))
}

func (e *testEditor) ValidateReplaceRanges(edits []Replacement, options ReplaceRangesOptions) error {
	return mapEditorError(e.Editor.ValidateReplaceRanges(toTextReplacements(edits), toTextReplaceOptions(options)))
}

func (e *testEditor) TrackHistory() (HistoryCursor, int, bool) {
	cursor, size, ok := e.Editor.TrackHistory()
	return wrapHistoryCursor(cursor), size, ok
}

func (e *testEditor) HistorySince(cursor HistoryCursor) ([]HistoryFrame, HistoryCursor, bool) {
	native := text.HistoryCursor{}
	if value, ok := cursor.Value().(text.HistoryCursor); ok {
		native = value
	}
	frames, next, ok := e.Editor.HistorySince(native)
	if !ok {
		return nil, wrapHistoryCursor(next), false
	}
	out := make([]HistoryFrame, len(frames))
	for i, frame := range frames {
		steps := make([]HistoryStep, len(frame.Steps))
		for j, step := range frame.Steps {
			steps[j] = HistoryStep{
				Operation:   HistoryOperation(step.Operation),
				Primitive:   HistoryPrimitive(step.Primitive),
				Position:    step.Position,
				Length:      step.Length,
				BeforeBytes: step.BeforeBytes,
				AfterBytes:  step.AfterBytes,
				Context: HistoryContext{
					Current:      step.Context.Current,
					Save:         step.Context.Save,
					Detach:       step.Context.Detach,
					RetainedFrom: step.Context.RetainedFrom,
					RetainedTo:   step.Context.RetainedTo,
					Collecting:   step.Context.Collecting,
				},
			}
		}
		out[i] = HistoryFrame{
			From:        wrapHistoryCursor(frame.From),
			To:          wrapHistoryCursor(frame.To),
			BeforeBytes: frame.BeforeBytes,
			AfterBytes:  frame.AfterBytes,
			Steps:       steps,
		}
	}
	return out, wrapHistoryCursor(next), true
}

func (e *testEditor) EditsSince(cursor uint64, dst []Edit) ([]Edit, uint64, bool) {
	var nativeDst []text.Edit
	if cap(dst) > 0 {
		nativeDst = make([]text.Edit, 0, cap(dst))
	}
	edits, next, ok := e.Editor.EditsSince(cursor, nativeDst)
	out := make([]Edit, len(edits))
	for i, edit := range edits {
		out[i] = Edit(edit)
	}
	return out, next, ok
}

func wrapHistoryCursor(cursor text.HistoryCursor) HistoryCursor {
	if cursor == (text.HistoryCursor{}) {
		return HistoryCursor{}
	}
	return HistoryCursorOf(cursor)
}

func toTextReplacements(edits []Replacement) []text.Replacement {
	if edits == nil {
		return nil
	}
	out := make([]text.Replacement, len(edits))
	for i, edit := range edits {
		out[i] = text.Replacement{Range: text.Range(edit.Range), Text: edit.Text}
	}
	return out
}

func toTextReplaceOptions(options ReplaceRangesOptions) text.ReplaceRangesOptions {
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
		return ErrUndoBudget
	}
	return err
}
