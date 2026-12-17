package keybindings

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// Every action on the fixed shared Tab list can store bare Tab, alone and
// with the others, and the stored text reads back the same.
func TestBareTabOnSharedListRoundTrips(t *testing.T) {
	tabActions := []Action{SourceIndentSelection, ListIndent, TableCellNext, HTMLTableCellNext, CodeIndent}
	for _, sample := range platforms {
		onPlatform(t, sample.platform)
		for _, style := range Styles() {
			all := Overrides{}.WithStyle(style)
			for _, action := range tabActions {
				one, err := Overrides{}.WithStyle(style).Bind(action, keymap.Chord{Key: gfx.KeyTab})
				if err != nil {
					t.Fatalf("%s/%d: bind Tab to %s: %v", sample.name, style, action.ID(), err)
				}
				roundTrip(t, one)
				if all, err = all.Bind(action, keymap.Chord{Key: gfx.KeyTab}); err != nil {
					t.Fatalf("%s/%d: bind Tab to %s with the others: %v", sample.name, style, action.ID(), err)
				}
			}
			roundTrip(t, all)
		}
	}
	var loaded Overrides
	if err := json.Unmarshal([]byte(`{"format.bold":"tab"}`), &loaded); !errors.Is(err, ErrReservedChord) {
		t.Fatalf("bare Tab for an action outside the list = %v", err)
	}
}

func roundTrip(t *testing.T, bindings Overrides) {
	t.Helper()
	encoded, err := json.Marshal(bindings)
	if err != nil {
		t.Fatal(err)
	}
	loaded := Overrides{}.WithStyle(bindings.Style())
	if err := json.Unmarshal(encoded, &loaded); err != nil || loaded != bindings {
		t.Fatalf("%s did not read back: %v", encoded, err)
	}
}

// A yielding action whose own binding is paused here uses its inherited key;
// recording that key elsewhere takes it, as loading the result does.
func TestRecordingTakesInheritedKeyOfPausedYieldingAction(t *testing.T) {
	onPlatform(t, PlatformOther)
	samples := []struct {
		action Action
		chord  keymap.Chord
	}{
		{PastePlain, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: 'v'}},
		{InterfaceReset, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: '0'}},
		{FontReset, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt | gfx.ModifierShift, Char: '0'}},
	}
	for _, sample := range samples {
		var paused Overrides
		if err := json.Unmarshal([]byte(`{"`+sample.action.ID()+`":"primary+ctrl+i"}`), &paused); err != nil {
			t.Fatal(err)
		}
		if _, ok := paused.Suspended(sample.action); !ok || !containsChord(paused.Chords(sample.action), sample.chord) {
			t.Fatalf("%s: setup is not paused with its inherited key", sample.action.ID())
		}
		recorded, err := paused.Bind(FormatBold, sample.chord)
		if err != nil {
			t.Fatalf("%s: recording its inherited key failed: %v", sample.action.ID(), err)
		}
		encoded, _ := json.Marshal(recorded)
		var loaded Overrides
		if err := json.Unmarshal(encoded, &loaded); err != nil || loaded.ResolveChord(sample.chord, ContextRich) != FormatBold {
			t.Fatalf("%s: loading the recorded result differs: %v", sample.action.ID(), err)
		}
	}
	// CopyPlain's key stays reserved before the exemption applies.
	var paused Overrides
	_ = json.Unmarshal([]byte(`{"format.copy_plain":"primary+ctrl+i"}`), &paused)
	if _, err := paused.Bind(FormatBold, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: 'c'}); !errors.Is(err, ErrReservedChord) {
		t.Fatalf("Ctrl+Shift+C = %v, want reserved", err)
	}
	// An active user binding of a yielding action still blocks.
	active, err := Overrides{}.Bind(PastePlain, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	var conflict *ConflictError
	if _, err := active.Bind(FormatBold, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'k'}); !errors.As(err, &conflict) {
		t.Fatalf("taking an active user key = %v", err)
	}
}

func TestQueriesReturnCopies(t *testing.T) {
	onPlatform(t, PlatformOther)
	var bindings Overrides
	bindings.Chords(FormatBold)[0] = keymap.Chord{Key: gfx.KeyF3}
	bindings.StyleChords(FormatBold)[0] = keymap.Chord{Key: gfx.KeyF3}
	typora := Overrides{}.WithStyle(StyleTypora)
	if yielded := typora.Yielded(FontIncrease); len(yielded) > 0 {
		yielded[0].By = FormatBold
	}
	if got := (Overrides{}).Chords(FormatBold); got[0] == (keymap.Chord{Key: gfx.KeyF3}) {
		t.Fatal("changing a returned slice changed the shared table")
	}
	for _, yielded := range typora.Yielded(FontIncrease) {
		if yielded.By == FormatBold {
			t.Fatal("changing a returned yield changed the shared table")
		}
	}
}

func TestStoredTextIsKeptUntilRecordedAgain(t *testing.T) {
	onPlatform(t, PlatformOther)
	var loaded Overrides
	if err := json.Unmarshal([]byte(`{"format.highlight":"shift+ctrl+E"}`), &loaded); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(loaded)
	if string(encoded) != `{"format.highlight":"shift+ctrl+E"}` {
		t.Fatalf("stored text changed: %s", encoded)
	}
	if loaded.ResolveChord(keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: 'e'}, ContextRich) != FormatHighlight {
		t.Fatal("the kept text does not dispatch")
	}
	var canonical Overrides
	_ = json.Unmarshal([]byte(`{"format.highlight":"ctrl+shift+e"}`), &canonical)
	if !canonical.SameBindings(loaded) {
		t.Fatal("two spellings of one chord are not the same binding")
	}
	recorded, err := loaded.Bind(FormatHighlight, keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	if encoded, _ = json.Marshal(recorded); string(encoded) != `{"format.highlight":"primary+alt+k"}` {
		t.Fatalf("a binding recorded again kept the old text: %s", encoded)
	}
	// Two spellings of one chord on two actions are one stored chord.
	if err := json.Unmarshal([]byte(`{"format.bold":"shift+ctrl+E","format.italic":"ctrl+shift+e"}`), new(Overrides)); err == nil {
		t.Fatal("the same chord spelled twice was accepted")
	}
}

func TestSuspensionShowsRecordedChord(t *testing.T) {
	onPlatform(t, PlatformOther)
	var loaded Overrides
	_ = json.Unmarshal([]byte(`{"format.italic":"primary+ctrl+i"}`), &loaded)
	suspension, _ := loaded.Suspended(FormatItalic)
	chord, platform := suspension.Recorded()
	if platform != PlatformDarwin || chord != (keymap.Chord{Modifiers: gfx.ModifierMeta | gfx.ModifierControl, Char: 'i'}) {
		t.Fatalf("recorded = %+v on %v", chord, platform)
	}
}
