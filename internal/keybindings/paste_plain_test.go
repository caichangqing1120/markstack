package keybindings

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestPastePlainDefaultYieldsOnlyToAnExplicitBinding(t *testing.T) {
	chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'v'}
	event := shortcut("V", chord.Modifiers)
	defaults := Overrides{}
	if defaults.Resolve(event, ContextRich) != PastePlain || len(defaults.Chords(PastePlain)) != 1 {
		t.Fatal("plain paste has no default shortcut")
	}
	var loaded Overrides
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+shift+v"}`), &loaded); err != nil {
		t.Fatalf("an existing explicit shortcut invalidated preferences: %v", err)
	}
	if loaded.Resolve(event, ContextRich) != FormatBold || loaded.Matches(PastePlain, event) || len(loaded.Chords(PastePlain)) != 0 {
		t.Fatal("the added default shadowed the existing explicit shortcut")
	}
	if _, err := json.Marshal(loaded); err != nil {
		t.Fatalf("existing explicit shortcut cannot be saved: %v", err)
	}
	bound, err := defaults.Bind(FormatBold, chord)
	if err != nil || bound != loaded {
		t.Fatalf("explicitly binding the added default failed: %v", err)
	}
	if restored := bound.Reset(FormatBold); restored.Resolve(event, ContextRich) != PastePlain {
		t.Fatal("reset did not restore the plain paste default")
	}
	explicit, err := defaults.Bind(PastePlain, chord)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := explicit.Bind(FormatBold, chord)
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.With != PastePlain || unchanged != explicit {
		t.Fatalf("explicit plain paste shortcut lost normal conflict checks: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+shift+v","format.paste_plain":"primary+shift+v"}`), &loaded); err == nil {
		t.Fatal("two explicit shortcuts were accepted")
	}
}
