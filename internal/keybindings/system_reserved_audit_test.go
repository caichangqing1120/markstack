package keybindings

import (
	"errors"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestNextInputSourceChordStaysSystemReserved(t *testing.T) {
	defaults := Overrides{}
	chord := keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: ' '}
	updated, err := defaults.Bind(FormatBold, chord)
	if !errors.Is(err, ErrReservedChord) || updated != defaults {
		t.Fatalf("Control+Shift+Space should remain an OS input-source shortcut: bindings=%+v err=%v", updated, err)
	}
}

func TestModifiedSpaceKeyFormsResolveTheSameBinding(t *testing.T) {
	if keymap.Primary != gfx.ModifierMeta {
		t.Skip("macOS Command+Shift+Space binding")
	}
	chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: ' '}
	bindings, err := (Overrides{}).Bind(FileNew, chord)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []gfx.KeyEvent{
		{Key: gfx.KeySpace, Modifiers: chord.Modifiers},
		{Text: " ", Modifiers: chord.Modifiers},
	} {
		if got := bindings.Resolve(event, ContextGlobal); got != FileNew {
			t.Fatalf("event %+v resolved to %s, want FileNew", event, got.ID())
		}
	}
}
