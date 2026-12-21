package keybindings

import (
	"errors"
	"testing"

	"github.com/vivaui/viva/keymap"
)

func TestNextInputSourceChordStaysSystemReserved(t *testing.T) {
	defaults := Overrides{}
	chord := keymap.Chord{Modifiers: modControl | modShift, Char: ' '}
	updated, err := defaults.Bind(FormatBold, chord)
	if !errors.Is(err, ErrReservedChord) || updated != defaults {
		t.Fatalf("Control+Shift+Space should remain an OS input-source shortcut: bindings=%+v err=%v", updated, err)
	}
}

func TestModifiedSpaceKeyFormsResolveTheSameBinding(t *testing.T) {
	if keymap.Primary != modMeta {
		t.Skip("macOS Command+Shift+Space binding")
	}
	chord := keymap.Chord{Modifiers: keymap.Primary | modShift, Char: ' '}
	bindings, err := (Overrides{}).Bind(FileNew, chord)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []KeyEvent{
		{Key: keySpace, Modifiers: uint8(chord.Modifiers)},
		{Text: " ", Modifiers: uint8(chord.Modifiers)},
	} {
		if got := bindings.Resolve(event, ContextGlobal); got != FileNew {
			t.Fatalf("event %+v resolved to %s, want FileNew", event, got.ID())
		}
	}
}
