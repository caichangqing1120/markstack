package keybindings

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

var platforms = []struct {
	name     string
	platform Platform
}{{"other", PlatformOther}, {"darwin", PlatformDarwin}}

func onPlatform(t *testing.T, platform Platform) {
	t.Helper()
	t.Cleanup(UsePlatform(platform))
}

func resolved(t *testing.T, platform Platform, chord keymap.Chord) keymap.Chord {
	t.Helper()
	value, ok := resolve(platform, chord)
	if !ok {
		t.Fatalf("chord %+v cannot be pressed on %v", chord, platform)
	}
	return Normalize(value)
}

func scopesOverlap(first, second scope) bool {
	for context := ContextGlobal; context <= ContextSource; context++ {
		if available(first, context) && available(second, context) {
			return true
		}
	}
	return false
}

func describeYields(table *baseTable) []string {
	var lines []string
	for action := Action(1); action < actionCount; action++ {
		for _, yielded := range table.yielded[action] {
			lines = append(lines, action.ID()+"<"+yielded.By.ID()+":"+yielded.Chord.Label())
		}
	}
	sort.Strings(lines)
	return lines
}

// Invariants 1-5 of the design, for every style on both platforms.
func TestStyleBaseTablesKeepInvariants(t *testing.T) {
	deletes := []Action{TableDelete, TableColumnDelete, TableRowDelete}
	writing := map[Action]bool{}
	for action := Action(1); action < actionCount; action++ {
		if _, _, category := action.Labels(); category == "format" {
			writing[action] = true
		}
	}
	for _, sample := range platforms {
		for _, style := range Styles() {
			t.Run(fmt.Sprintf("%s/%d", sample.name, style), func(t *testing.T) {
				table := base(style, sample.platform)
				owners := map[keymap.Chord][]Action{}
				for action := Action(1); action < actionCount; action++ {
					for _, chord := range table.chords[action] {
						owners[chord] = append(owners[chord], action)
					}
				}
				for chord, actions := range owners {
					for i := range actions {
						for j := i + 1; j < len(actions); j++ {
							a, b := actions[i], actions[j]
							if scopesOverlap(definitions[a].scope, definitions[b].scope) && !shared(sample.platform, style, true, chord, a, b) {
								t.Errorf("%s and %s share %s", a.ID(), b.ID(), chord.Label())
							}
							if !shared(sample.platform, style, true, chord, a, b) && !scopesOverlap(definitions[a].scope, definitions[b].scope) {
								t.Errorf("%s and %s share %s outside the shared list", a.ID(), b.ID(), chord.Label())
							}
						}
					}
				}
				for action, list := range styleTables[style][sample.platform] {
					for _, chord := range list {
						value := resolved(t, sample.platform, chord)
						if defaultMatches(sample.platform, action, value) {
							continue
						}
						if err := allowedFor(sample.platform, value); err != nil {
							t.Errorf("new style key %s for %s is reserved: %v", value.Label(), action.ID(), err)
						}
					}
				}
				for _, del := range deletes {
					for _, chord := range table.chords[del] {
						for _, other := range owners[chord] {
							if writing[other] {
								t.Errorf("delete action %s shares %s with %s", del.ID(), chord.Label(), other.ID())
							}
						}
					}
				}
				hardcoded := []keymap.Chord{
					named(P|gfx.ModifierAlt, gfx.KeyLeft), named(P|gfx.ModifierAlt, gfx.KeyRight),
					char(gfx.ModifierAlt|gfx.ModifierShift, ' '),
					char(P, 'z'), char(P, 'y'), char(P|gfx.ModifierShift, 'z'),
				}
				for _, chord := range hardcoded {
					if holders := owners[resolved(t, sample.platform, chord)]; len(holders) != 0 {
						t.Errorf("style key %s is a hard-coded global shortcut held by %v", chord.Label(), holders)
					}
				}
				for action := Action(1); action < actionCount; action++ {
					if definitions[action].scope == scopeGlobal && containsChord(table.chords[action], resolved(t, sample.platform, named(0, gfx.KeyF2))) {
						t.Errorf("%s takes the global F2 the file tree uses", action.ID())
					}
				}
			})
		}
	}
}

// Invariant 3: the yields match the design's list exactly.
func TestStyleYieldsMatchDesign(t *testing.T) {
	expect := map[Platform]map[Style][]string{
		PlatformOther: {
			StyleTypora: {
				"tab.next<format.bullet:Ctrl+Shift+]",
				"tab.previous<format.ordered:Ctrl+Shift+[",
				"table.align_left<view.outline:Ctrl+Shift+1",
				"table.column_delete<format.code_block:Ctrl+Shift+K",
				"table.column_right<view.sidebar:Ctrl+Shift+L",
				"table.delete<font.reset:Ctrl+Shift+0",
				"view.format_bar<format.math_block:Ctrl+Shift+M",
			},
		},
		PlatformDarwin: {
			StyleTypora: {"table.column_right<view.sidebar:Cmd+Shift+L"},
		},
	}
	for _, sample := range platforms {
		for _, style := range Styles() {
			got := describeYields(base(style, sample.platform))
			wanted := expect[sample.platform][style]
			if strings.Join(got, "\n") != strings.Join(wanted, "\n") {
				t.Errorf("%s style %d yields:\n%s\nwant:\n%s", sample.name, style, strings.Join(got, "\n"), strings.Join(wanted, "\n"))
			}
		}
	}
	moved := base(StyleTypora, PlatformDarwin).moved[WritingTypewriter]
	if len(moved) != 1 || moved[0].By != FormatTable || moved[0].Chord != resolved(t, PlatformDarwin, char(P|gfx.ModifierAlt, 't')) {
		t.Fatalf("macOS Typora typewriter move = %+v", moved)
	}
	for _, sample := range platforms {
		for _, style := range Styles() {
			tbl := base(style, sample.platform)
			if len(tbl.moved[SearchDocument]) != 0 || len(tbl.moved[SearchFilename]) != 0 {
				t.Fatalf("%s style %d reported spurious search moves: doc=%+v file=%+v", sample.name, style, tbl.moved[SearchDocument], tbl.moved[SearchFilename])
			}
		}
	}
}

func TestInsertTableKeysPerStyle(t *testing.T) {
	tableKey := char(P|gfx.ModifierAlt|gfx.ModifierShift, 't')
	for _, sample := range platforms {
		onPlatform(t, sample.platform)
		for style, want := range map[Style][]keymap.Chord{
			StyleDefault: {tableKey},
			StyleVSCode:  {tableKey},
			StyleTypora:  map[Platform][]keymap.Chord{PlatformOther: {char(P, 't'), tableKey}, PlatformDarwin: {char(P|gfx.ModifierAlt, 't'), tableKey}}[sample.platform],
		} {
			got := (Overrides{}).WithStyle(style).Chords(FormatTable)
			if len(got) != len(want) {
				t.Fatalf("%s style %d table keys = %v", sample.name, style, got)
			}
			for i := range want {
				if got[i] != resolved(t, sample.platform, want[i]) {
					t.Errorf("%s style %d table key %d = %s", sample.name, style, i, got[i].Label())
				}
			}
		}
		for _, style := range Styles() {
			chord := resolved(t, sample.platform, tableKey)
			if owner := (Overrides{}).WithStyle(style).ResolveChord(chord, ContextMarkdown); owner != FormatTable {
				t.Errorf("%s style %d: %s resolves %s", sample.name, style, chord.Label(), owner.ID())
			}
		}
	}
}

// Invariant 6: a key the style cancelled never returns to the delete action
// when other actions are rebound, but the user can bind the delete action.
func TestCancelledStyleKeysStayCancelledAfterUserRebinding(t *testing.T) {
	onPlatform(t, PlatformOther)
	typora := (Overrides{}).WithStyle(StyleTypora)
	moved, err := typora.Bind(FormatCodeBlock, keymap.Chord{Key: gfx.KeyF2})
	if err != nil {
		t.Fatal(err)
	}
	moved, err = moved.Bind(FontReset, keymap.Chord{Key: gfx.KeyF3})
	if err != nil {
		t.Fatal(err)
	}
	ctrlShift := gfx.ModifierControl | gfx.ModifierShift
	for _, chord := range []keymap.Chord{{Modifiers: ctrlShift, Char: 'k'}, {Modifiers: ctrlShift, Char: '0'}} {
		if owner := moved.ResolveChord(chord, ContextTable); owner != None {
			t.Errorf("%s returned to %s", chord.Label(), owner.ID())
		}
	}
	if len(moved.Chords(TableColumnDelete)) != 0 || len(moved.Chords(TableDelete)) != 0 {
		t.Fatal("a delete action regained a key")
	}
	own, err := moved.Bind(TableColumnDelete, keymap.Chord{Key: gfx.KeyF6})
	if err != nil || own.ResolveChord(keymap.Chord{Key: gfx.KeyF6}, ContextTable) != TableColumnDelete {
		t.Fatalf("binding the delete action itself failed: %v", err)
	}
}

func TestRecordingOrderReservedBeforeYieldingDefaults(t *testing.T) {
	for _, sample := range platforms {
		onPlatform(t, sample.platform)
		primary := primaryFor(sample.platform)
		paste := keymap.Chord{Modifiers: primary | gfx.ModifierShift, Char: 'v'}
		bound, err := (Overrides{}).Bind(FormatBold, paste)
		if err != nil || bound.ResolveChord(paste, ContextRich) != FormatBold || len(bound.Chords(PastePlain)) != 0 {
			t.Fatalf("%s: plain paste default not recordable: %v", sample.name, err)
		}
		copyKey := keymap.Chord{Modifiers: primary | gfx.ModifierShift, Char: 'c'}
		unchanged, err := (Overrides{}).Bind(FormatBold, copyKey)
		if !errors.Is(err, ErrReservedChord) || unchanged != (Overrides{}) {
			t.Fatalf("%s: copy plain default was recordable: %v", sample.name, err)
		}
	}
}

func TestStoredSharedListIsFixedAndStyleSharingStaysInStyle(t *testing.T) {
	for _, sample := range []string{
		`{"format.highlight":"primary+shift+h"}`,
		`{"format.highlight":"primary+shift+h","table.column_left":"primary+shift+h"}`,
	} {
		var loaded Overrides
		if err := json.Unmarshal([]byte(sample), &loaded); err != nil {
			t.Fatalf("legacy shared key %s rejected: %v", sample, err)
		}
		chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'h'}
		if loaded.ResolveChord(chord, ContextMarkdown) != FormatHighlight || loaded.ResolveChord(chord, ContextTable) != TableColumnLeft {
			t.Fatalf("legacy shared key %s lost an owner", sample)
		}
		again, err := json.Marshal(loaded)
		if err != nil || string(again) != sample && !strings.Contains(sample, string(again[1:len(again)-1])) {
			t.Fatalf("legacy shared key changed on save: %s, %v", again, err)
		}
	}
	// Typora's Primary+Enter sharing is for inherited keys only; two stored
	// bindings on it are still a conflict.
	var loaded Overrides
	if err := json.Unmarshal([]byte(`{"table.row_below":"primary+enter","code.exit":"primary+enter"}`), &loaded); err == nil {
		t.Fatal("two stored bindings on the Typora-only shared key were accepted")
	}
	// Reloading after a style switch keeps the stored check unchanged.
	var typora Overrides
	typora = typora.WithStyle(StyleTypora)
	if err := json.Unmarshal([]byte(`{"table.row_below":"primary+enter","code.exit":"primary+enter"}`), &typora); err == nil {
		t.Fatal("the Typora style widened the stored shared list")
	}
	bound, err := (Overrides{}).WithStyle(StyleTypora).Bind(CodeExit, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Key: gfx.KeyEnter})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(bound)
	var reloaded Overrides
	reloaded = reloaded.WithStyle(StyleTypora)
	if err := json.Unmarshal(encoded, &reloaded); err != nil || reloaded != bound {
		t.Fatalf("binding saved under the Typora style did not reload: %v", err)
	}
}

func TestCrossPlatformBindingsSuspendAndKeepText(t *testing.T) {
	samples := []struct {
		name     string
		data     string
		platform Platform
		action   Action
		reason   SuspendReason
	}{
		{"unexpressible", `{"format.italic":"primary+ctrl+i"}`, PlatformOther, FormatItalic, SuspendUnexpressible},
		{"reserved", `{"format.quote":"primary+shift+q"}`, PlatformDarwin, FormatQuote, SuspendReserved},
		{"collision", `{"format.highlight":"primary+shift+e","format.strike":"ctrl+shift+e"}`, PlatformOther, FormatStrike, SuspendCollision},
	}
	for _, sample := range samples {
		t.Run(sample.name, func(t *testing.T) {
			onPlatform(t, sample.platform)
			var loaded Overrides
			if err := json.Unmarshal([]byte(sample.data), &loaded); err != nil {
				t.Fatalf("cross-platform binding rejected: %v", err)
			}
			suspension, ok := loaded.Suspended(sample.action)
			if !ok || suspension.Reason != sample.reason {
				t.Fatalf("suspension = %+v, %v", suspension, ok)
			}
			if len(loaded.Chords(sample.action)) == 0 && len(loaded.StyleChords(sample.action)) != 0 {
				t.Fatal("a suspended action lost its inherited keys")
			}
			again, err := json.Marshal(loaded)
			if err != nil {
				t.Fatal(err)
			}
			var original, saved map[string]string
			_ = json.Unmarshal([]byte(sample.data), &original)
			_ = json.Unmarshal(again, &saved)
			if fmt.Sprint(original) != fmt.Sprint(saved) {
				t.Fatalf("stored text changed: %s -> %s", sample.data, again)
			}
		})
	}
	onPlatform(t, PlatformOther)
	var loaded Overrides
	_ = json.Unmarshal([]byte(samples[2].data), &loaded)
	if loaded.ResolveChord(keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: 'e'}, ContextMarkdown) != FormatHighlight {
		t.Fatal("the binding written with primary did not win")
	}
	for _, bad := range []string{`{"format.highlight":"primary+shift+e","format.strike":"primary+shift+e"}`, `{"format.bold":"primary+primary+i"}`, `{"format.bold":"ctrl+ctrl+i"}`} {
		for _, sample := range platforms {
			onPlatform(t, sample.platform)
			var rejected Overrides
			if err := json.Unmarshal([]byte(bad), &rejected); err == nil {
				t.Errorf("%s accepted %s", sample.name, bad)
			}
		}
	}
}

func TestResetRejectsKeyReclaimedByRevivedBinding(t *testing.T) {
	onPlatform(t, PlatformOther)
	var loaded Overrides
	if err := json.Unmarshal([]byte(`{"palette.commands":"primary+shift+p","format.highlight":"ctrl+shift+p"}`), &loaded); err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Suspended(FormatHighlight); !ok {
		t.Fatal("highlight should be suspended on Windows")
	}
	with, conflict := loaded.ResetConflict(PaletteCommands)
	if !conflict || with != FormatHighlight {
		t.Fatalf("reset conflict = %s, %v", with.ID(), conflict)
	}
	if _, conflict := loaded.ResetConflict(FormatHighlight); conflict {
		t.Fatal("resetting the suspended binding itself reported a conflict")
	}
}

func TestStyleSwitchKeepsUserBindingsAndDisables(t *testing.T) {
	onPlatform(t, PlatformOther)
	custom := keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: 'q'}
	typora := (Overrides{}).WithStyle(StyleTypora)
	bound, err := typora.Bind(FormatHighlight, custom)
	if err == nil {
		t.Fatalf("recording over Typora quote should conflict: %+v", bound)
	}
	bound, err = (Overrides{}).Bind(FormatHighlight, custom)
	if err != nil {
		t.Fatal(err)
	}
	bound, _ = bound.Disable(FormatBold)
	for _, style := range []Style{StyleTypora, StyleVSCode, StyleDefault} {
		switched := bound.WithStyle(style)
		if switched.ResolveChord(custom, ContextMarkdown) != FormatHighlight || len(switched.Chords(FormatBold)) != 0 {
			t.Fatalf("style %d lost a user binding", style)
		}
	}
	quote := bound.WithStyle(StyleTypora)
	if got := quote.Chords(FormatQuote); len(got) != 1 || got[0] != (keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: 'q'}) {
		t.Fatalf("quote kept %v, want only Ctrl+Alt+Q", got)
	}
	if quote.ConflictCount() != 1 {
		t.Fatalf("conflict count = %d", quote.ConflictCount())
	}
	if restored := quote.Reset(FormatBold); len(restored.Chords(FormatBold)) != 1 {
		t.Fatal("reset did not re-enable the style key")
	}
}

func TestVSCodeStyleKeepsHistoryNavigationAndHeadingDirection(t *testing.T) {
	for _, sample := range platforms {
		onPlatform(t, sample.platform)
		vscode := (Overrides{}).WithStyle(StyleVSCode)
		primary := primaryFor(sample.platform)
		if vscode.ResolveChord(keymap.Chord{Modifiers: primary | gfx.ModifierShift, Char: ']'}, ContextMarkdown) != TabNext {
			t.Errorf("%s: Primary+Shift+] is not the next tab", sample.name)
		}
		for _, key := range []gfx.Key{gfx.KeyLeft, gfx.KeyRight} {
			if owner := vscode.ResolveChord(keymap.Chord{Modifiers: primary | gfx.ModifierAlt, Key: key}, ContextMarkdown); owner != None {
				t.Errorf("%s: history navigation key is taken by %s", sample.name, owner.ID())
			}
		}
	}
	onPlatform(t, PlatformOther)
	if (Overrides{}).WithStyle(StyleVSCode).ResolveChord(keymap.Chord{Modifiers: gfx.ModifierAlt, Char: 's'}, ContextMarkdown) != FormatStrike {
		t.Fatal("Alt+S is not strikethrough on Windows/Linux")
	}
}

func TestParseStyleKeepsUnknownNamesAsDefault(t *testing.T) {
	for _, style := range Styles() {
		if parsed, ok := ParseStyle(style.Name()); !ok || parsed != style {
			t.Fatalf("style %d did not round-trip its name", style)
		}
	}
	if style, ok := ParseStyle("obsidian"); ok || style != StyleDefault {
		t.Fatal("an unknown style did not read as default")
	}
}
