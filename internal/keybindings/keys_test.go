package keybindings

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestKeyAndModifierConstantsMatchKeymap(t *testing.T) {
	if modShift != int(gfx.ModifierShift) || modControl != int(gfx.ModifierControl) ||
		modAlt != int(gfx.ModifierAlt) || modMeta != int(gfx.ModifierMeta) || symPrimary != int(gfx.ModifierMeta)<<1 {
		t.Fatalf("modifier constants drifted: shift=%d control=%d alt=%d meta=%d symPrimary=%d",
			modShift, modControl, modAlt, modMeta, symPrimary)
	}
	names := []struct {
		value uint16
		name  string
	}{
		{keyTab, "tab"}, {keyEnter, "enter"}, {keyEscape, "escape"}, {keyLeft, "left"},
		{keyRight, "right"}, {keyUp, "up"}, {keyDown, "down"}, {keyHome, "home"},
		{keyEnd, "end"}, {keyBackspace, "backspace"}, {keyDelete, "delete"},
		{keyPageUp, "page_up"}, {keyPageDown, "page_down"}, {keyInsert, "insert"},
		{keyF1, "f1"}, {keyF2, "f2"}, {keyF3, "f3"}, {keyF4, "f4"}, {keyF5, "f5"},
		{keyF6, "f6"}, {keyF7, "f7"}, {keyF8, "f8"}, {keyF9, "f9"}, {keyF10, "f10"},
		{keyF11, "f11"}, {keyF12, "f12"},
	}
	for _, item := range names {
		chord, ok := keymap.Parse(0, item.name)
		if !ok {
			t.Fatalf("keymap.Parse rejected %q", item.name)
		}
		if keyOf(chord) != item.value {
			t.Fatalf("key constant for %q = %d, keymap uses %d", item.name, item.value, keyOf(chord))
		}
	}
	space, ok := chordFromEvent(KeyEvent{Key: keySpace})
	if !ok || space.Char != ' ' {
		t.Fatalf("space key did not become a space chord: %+v ok=%v", space, ok)
	}
}

func TestChordFromEventMatchesKeymapFromEvent(t *testing.T) {
	cases := []KeyEvent{
		{Key: keyTab, Modifiers: modControl},
		{Key: keyEnter, Modifiers: modAlt},
		{Key: keySpace, Modifiers: modShift},
		{Text: "P", Modifiers: modMeta | modShift},
		{Text: "x"},
		{Release: true, Text: "a"},
		{Text: "ab"},
	}
	for _, event := range cases {
		got, gotOK := chordFromEvent(event)
		want, wantOK := keymap.FromEvent(gfx.KeyEvent{
			Key:       gfx.Key(event.Key),
			Modifiers: gfx.Modifiers(event.Modifiers),
			Text:      event.Text,
			Release:   event.Release,
		})
		if gotOK != wantOK || (gotOK && Normalize(got) != Normalize(want)) {
			t.Fatalf("event %+v chord = %+v/%v, keymap = %+v/%v", event, got, gotOK, want, wantOK)
		}
		if event.Release {
			if _, ok := eventChord(event); ok {
				t.Fatalf("release event %+v resolved as a chord", event)
			}
		}
	}
}
