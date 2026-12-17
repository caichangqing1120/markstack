package keybindings

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func shortcut(char string, modifiers gfx.Modifiers) gfx.KeyEvent {
	return gfx.KeyEvent{Text: char, Modifiers: modifiers}
}

func TestDefaultTableRightAlignmentAvoidsReservedSystemChord(t *testing.T) {
	chords := (Overrides{}).Chords(TableAlignRight)
	if len(chords) != 1 {
		t.Fatalf("right alignment default chords=%v", chords)
	}
	if err := allowed(chords[0]); err != nil {
		t.Fatalf("right alignment default uses a reserved system chord: %v", err)
	}
}

func TestDefaultActionsResolveInTheirContext(t *testing.T) {
	bindings := Overrides{}
	primary := keymap.Primary
	for _, sample := range []struct {
		event   gfx.KeyEvent
		context Context
		want    Action
	}{
		{shortcut("S", primary), ContextGlobal, FileSave},
		{shortcut("P", primary|gfx.ModifierShift), ContextGlobal, PaletteCommands},
		{shortcut("1", gfx.ModifierAlt), ContextGlobal, TabSelect1},
		{shortcut("{", primary|gfx.ModifierShift), ContextGlobal, TabPrevious},
		{shortcut("}", primary|gfx.ModifierShift), ContextGlobal, TabNext},
		{gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierControl}, ContextGlobal, TabNext},
		{gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierControl | gfx.ModifierShift}, ContextGlobal, TabPrevious},
		{shortcut("1", primary|gfx.ModifierAlt), ContextGlobal, ViewSource},
		{shortcut("M", primary|gfx.ModifierShift), ContextGlobal, ViewFormatBar},
		{shortcut("1", primary), ContextMarkdown, FormatHeading1},
		{shortcut("+", primary|gfx.ModifierShift), ContextGlobal, FontIncrease},
		{shortcut("H", primary|gfx.ModifierShift), ContextMarkdown, FormatHighlight},
		{shortcut("H", primary|gfx.ModifierShift), ContextTable, TableColumnLeft},
		{shortcut("!", primary|gfx.ModifierShift), ContextTable, TableAlignLeft},
		{shortcut("/", primary), ContextRich, SlashOpen},
		{shortcut("/", primary), ContextMarkdown, None},
		{shortcut("L", primary|gfx.ModifierAlt), ContextCode, CodeLanguage},
		{gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: primary}, ContextCode, CodeExit},
	} {
		if got := bindings.Resolve(sample.event, sample.context); got != sample.want {
			t.Errorf("resolve %+v in %v = %s, want %s", sample.event, sample.context, got.ID(), sample.want.ID())
		}
	}
	if err := bindings.Validate(); err != nil {
		t.Fatalf("existing contextual defaults are invalid: %v", err)
	}
}

func TestBindReplaceDisableAndRestore(t *testing.T) {
	defaults := Overrides{}
	chord, ok := keymap.Parse(keymap.Primary|gfx.ModifierAlt, "k")
	if !ok {
		t.Fatal("invalid test chord")
	}
	changed, err := defaults.Bind(FormatBold, chord)
	if err != nil {
		t.Fatal(err)
	}
	if changed == defaults || !changed.Matches(FormatBold, shortcut("K", chord.Modifiers)) || changed.Matches(FormatBold, shortcut("b", keymap.Primary)) {
		t.Fatal("custom binding did not replace only this action's defaults")
	}
	disabled, err := changed.Disable(FormatBold)
	if err != nil || disabled.Resolve(shortcut("b", keymap.Primary), ContextMarkdown) != None || disabled.Matches(FormatBold, shortcut("k", chord.Modifiers)) {
		t.Fatalf("disabled binding still resolves: %v", err)
	}
	if restored := disabled.Reset(FormatBold); restored != defaults {
		t.Fatalf("reset did not restore the exact default state: %+v", restored)
	}
	if zh, en, category := FormatBold.Labels(); zh != "加粗" || en != "Bold" || category != "format" {
		t.Fatalf("missing action metadata: %q, %q, %q", zh, en, category)
	}
}

func TestBindingOneDefaultAliasDoesNotRestoreEveryAlias(t *testing.T) {
	defaults := Overrides{}
	selected := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: '='}
	changed, err := defaults.Bind(FontIncrease, selected)
	if err != nil {
		t.Fatal(err)
	}
	if changed == defaults || len(changed.Chords(FontIncrease)) != 1 || !changed.Matches(FontIncrease, shortcut("+", selected.Modifiers)) || changed.Matches(FontIncrease, shortcut("=", keymap.Primary)) {
		t.Fatalf("binding one alias restored every font shortcut: %+v", changed.Chords(FontIncrease))
	}
	if restored := changed.Reset(FontIncrease); restored != defaults || len(restored.Chords(FontIncrease)) != 3 {
		t.Fatal("reset did not restore the three defaults")
	}
}

func TestRenderedViewStartsUnboundCanBindAndPersist(t *testing.T) {
	defaults := Overrides{}
	if ViewRendered.ID() != "view.rendered" {
		t.Fatalf("unstable rendered action ID %q", ViewRendered.ID())
	}
	if zh, en, category := ViewRendered.Labels(); zh != "排版模式" || en != "Rendered Mode" || category != "view" {
		t.Fatalf("missing rendered view metadata: %q, %q, %q", zh, en, category)
	}
	if chords := defaults.Chords(ViewRendered); len(chords) != 0 {
		t.Fatalf("rendered view unexpectedly has a default: %+v", chords)
	}
	event := shortcut("4", keymap.Primary|gfx.ModifierAlt)
	if got := defaults.Resolve(event, ContextGlobal); got != None {
		t.Fatalf("unbound rendered action resolved as %s", got.ID())
	}
	bound, err := defaults.Bind(ViewRendered, keymap.Chord{Modifiers: event.Modifiers, Char: '4'})
	if err != nil || bound.Resolve(event, ContextGlobal) != ViewRendered {
		t.Fatalf("rendered binding did not resolve: %v", err)
	}
	encoded, err := json.Marshal(bound)
	if err != nil || !strings.Contains(string(encoded), `"view.rendered":"primary+alt+4"`) {
		t.Fatalf("rendered binding did not persist: %s, %v", encoded, err)
	}
	var loaded Overrides
	if err := json.Unmarshal(encoded, &loaded); err != nil || loaded != bound || loaded.Reset(ViewRendered) != defaults {
		t.Fatalf("rendered binding did not roundtrip/reset: %+v, %v", loaded, err)
	}
}

func TestBindRejectsCollisionsAndReservedKeysWithoutMutation(t *testing.T) {
	defaults := Overrides{}
	for _, sample := range []struct {
		name  string
		chord keymap.Chord
		with  Action
	}{
		{"format default", keymap.Chord{Modifiers: keymap.Primary, Char: 'i'}, FormatItalic},
		{"table and format default", keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'h'}, FormatHighlight},
		{"shifted punctuation alias", keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: '!'}, TableAlignLeft},
		{"tab alias", keymap.Chord{Modifiers: gfx.ModifierControl, Key: gfx.KeyTab}, TabNext},
	} {
		t.Run(sample.name, func(t *testing.T) {
			unchanged, err := defaults.Bind(FormatBold, sample.chord)
			var conflict *ConflictError
			if !errors.As(err, &conflict) || conflict.With != sample.with || unchanged != defaults {
				t.Fatalf("bind = %+v, %v, expected conflict with %s", unchanged, err, sample.with.ID())
			}
		})
	}
	for _, chord := range []keymap.Chord{
		{Char: 'a'},
		{Modifiers: gfx.ModifierShift, Char: 'a'},
		{Modifiers: keymap.Primary, Char: 'c'},
		{Modifiers: keymap.Primary, Char: 'q'},
		{Modifiers: gfx.ModifierAlt, Char: ' '},
		{Modifiers: gfx.ModifierControl, Char: ' '},
		{Modifiers: gfx.ModifierAlt, Key: gfx.KeyTab},
		{Modifiers: keymap.Primary, Key: gfx.KeyEscape},
	} {
		if unchanged, err := defaults.Bind(FormatBold, chord); err == nil || unchanged != defaults {
			t.Errorf("reserved or text chord %+v was accepted: %v", chord, err)
		}
	}
	if keymap.Primary == gfx.ModifierMeta {
		for _, chord := range []keymap.Chord{
			{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'q'},
			{Modifiers: keymap.Primary | gfx.ModifierControl, Char: 'q'},
			{Modifiers: keymap.Primary | gfx.ModifierControl, Char: 'f'},
			{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: ' '},
		} {
			if unchanged, err := defaults.Bind(FormatBold, chord); err == nil || unchanged != defaults {
				t.Errorf("macOS reserved chord %+v was accepted: %v", chord, err)
			}
		}
	}
}

func TestZoomDefaultsRespectSavedShortcuts(t *testing.T) {
	for _, action := range []Action{FontReset, InterfaceReset} {
		chord := (Overrides{}).Chords(action)[0]
		event := shortcut("0", chord.Modifiers)
		var saved Overrides
		if err := json.Unmarshal([]byte("{\"format.bold\":\""+savedChord(chord)+"\"}"), &saved); err != nil {
			t.Fatal(err)
		}
		if saved.Resolve(event, ContextRich) != FormatBold || len(saved.Chords(action)) != 0 {
			t.Fatalf("%v shadowed custom shortcut", action)
		}
		if saved.Reset(FormatBold).Resolve(event, ContextRich) != action {
			t.Fatalf("reset lost %v", action)
		}
	}
}

func TestOverridesJSONIsSparseValidatedAndComparable(t *testing.T) {
	var defaults Overrides
	data, err := json.Marshal(defaults)
	if err != nil || string(data) != "{}" {
		t.Fatalf("default JSON = %q, %v", data, err)
	}
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: '9'}
	changed, err := defaults.Bind(FormatBold, custom)
	if err != nil {
		t.Fatal(err)
	}
	changed, err = changed.Disable(FormatItalic)
	if err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal(changed)
	if err != nil || !strings.Contains(string(data), `"format.bold":"primary+shift+9"`) || !strings.Contains(string(data), `"format.italic":""`) {
		t.Fatalf("sparse JSON = %q, %v", data, err)
	}
	var decoded Overrides
	if err := json.Unmarshal(data, &decoded); err != nil || decoded != changed {
		t.Fatalf("roundtrip = %+v, %v", decoded, err)
	}
	for _, bad := range []string{
		`{"unknown.action":"primary+b"}`,
		`{"format.bold":"primary+alt+k","format.bold":""}`,
		`{"format.bold":"b"}`,
		`{"format.bold":"primary+c"}`,
		`{"format.bold":"primary+alt+k","format.italic":"primary+alt+k"}`,
		`{"format.bold":null}`,
	} {
		before := decoded
		if err := json.Unmarshal([]byte(bad), &decoded); err == nil || decoded != before {
			t.Errorf("invalid overrides %s changed state or were accepted: %+v, %v", bad, decoded, err)
		}
	}
	// A binding that takes another action's inherited key loads: switching
	// styles changes which keys are inherited, so the inherited key yields.
	var occupying Overrides
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+i"}`), &occupying); err != nil {
		t.Fatalf("binding over an inherited key was rejected: %v", err)
	}
	italic := shortcut("i", keymap.Primary)
	if occupying.Resolve(italic, ContextMarkdown) != FormatBold || len(occupying.Chords(FormatItalic)) != 0 {
		t.Fatalf("italic kept the occupied key: %v", occupying.Chords(FormatItalic))
	}
	if occupied := occupying.Occupied(FormatItalic); len(occupied) != 1 || occupied[0].By != FormatBold || occupying.ConflictCount() != 1 {
		t.Fatalf("occupied italic key is not reported: %+v", occupied)
	}
}

func TestBareFunctionKeyBindingRoundTripsWithoutAllowingBareText(t *testing.T) {
	bound, err := (Overrides{}).Bind(PaletteFiles, keymap.Chord{Key: gfx.KeyF2})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(bound)
	if err != nil || string(encoded) != `{"palette.files":"f2"}` {
		t.Fatalf("bare function key JSON = %s, %v", encoded, err)
	}
	var loaded Overrides
	if err := json.Unmarshal(encoded, &loaded); err != nil || loaded != bound {
		t.Fatalf("bare function key did not roundtrip: %+v, %v", loaded, err)
	}
	if err := json.Unmarshal([]byte(`{"palette.files":"b"}`), &loaded); err == nil || loaded != bound {
		t.Fatalf("unmodified text chord was accepted or changed bindings: %+v, %v", loaded, err)
	}
}

func TestActionIDsAreStableAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, action := range Actions() {
		if action == None || action.ID() == "" || seen[action.ID()] {
			t.Fatalf("missing or duplicated action ID: %s", action.ID())
		}
		seen[action.ID()] = true
		zh, en, category := action.Labels()
		if zh == "" || en == "" || category == "" || action != ViewRendered && len((Overrides{}).Chords(action)) == 0 {
			t.Fatalf("incomplete action %s metadata", action.ID())
		}
	}
	for _, id := range []string{"palette.files", "file.save", "format.bold", "table.column_left", "code.exit", "view.format_bar", "format.table"} {
		if !seen[id] {
			t.Errorf("missing stable ID %s", id)
		}
	}
}
