package keybindings

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestContextTabActionsCanRebindDisableAndReset(t *testing.T) {
	defaults := Overrides{}
	if err := defaults.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		id       string
		context  Context
		modified gfx.Modifiers
	}{
		{"format.list_indent", ContextMarkdown, 0},
		{"format.list_outdent", ContextRich, gfx.ModifierShift},
		{"code.indent", ContextCode, 0},
		{"code.outdent", ContextCode, gfx.ModifierShift},
		{"table.cell_next", ContextTable, 0},
		{"table.cell_previous", ContextTable, gfx.ModifierShift},
		{"html_table.cell_next", ContextHTML, 0},
		{"html_table.cell_previous", ContextHTML, gfx.ModifierShift},
	} {
		t.Run(sample.id, func(t *testing.T) {
			action, ok := ParseAction(sample.id)
			if !ok || !slices.Contains(Actions(), action) {
				t.Fatalf("missing contextual action %s", sample.id)
			}
			if zh, en, category := action.Labels(); zh == "" || en == "" || category == "" {
				t.Fatalf("action %s absent from settings: %q, %q, %q", sample.id, zh, en, category)
			}
			original := gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: sample.modified}
			if got := defaults.Resolve(original, sample.context); got != action || defaults.Resolve(original, ContextGlobal) != None {
				t.Fatalf("default Tab %s resolves %s in %v", sample.id, got.ID(), sample.context)
			}
			bound, err := defaults.Bind(action, keymap.Chord{Key: gfx.KeyF5})
			if err != nil || bound.Resolve(original, sample.context) != None || bound.Resolve(gfx.KeyEvent{Key: gfx.KeyF5}, sample.context) != action {
				t.Fatalf("rebinding %s did not release Tab: %v", sample.id, err)
			}
			if err := bound.Validate(); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(bound)
			if err != nil {
				t.Fatal(err)
			}
			var decoded Overrides
			if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != bound {
				t.Fatalf("binding %s did not persist: %s, %v", sample.id, encoded, err)
			}
			disabled, err := bound.Disable(action)
			if err != nil || disabled.Resolve(gfx.KeyEvent{Key: gfx.KeyF5}, sample.context) != None || disabled.Resolve(original, sample.context) != None {
				t.Fatalf("disabled %s still resolves: %v", sample.id, err)
			}
			if restored := disabled.Reset(action); restored != defaults {
				t.Fatalf("reset %s did not restore default", sample.id)
			}
		})
	}
}

func TestContextTabDefaultsDoNotConflictWithDocumentTabs(t *testing.T) {
	bindings := Overrides{}
	for _, context := range []Context{ContextMarkdown, ContextRich, ContextTable, ContextCode, ContextHTML, ContextSource} {
		if got := bindings.Resolve(gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierControl}, context); got != TabNext {
			t.Fatalf("Ctrl+Tab context %v resolved %s", context, got.ID())
		}
		if got := bindings.Resolve(gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierControl | gfx.ModifierShift}, context); got != TabPrevious {
			t.Fatalf("Ctrl+Shift+Tab context %v resolved %s", context, got.ID())
		}
	}
}

func TestContextTabRebindingReportsConflictWithoutChangingOwner(t *testing.T) {
	first, _ := ParseAction("format.list_indent")
	second, _ := ParseAction("table.cell_next")
	custom := keymap.Chord{Key: gfx.KeyF5}
	bound, err := (Overrides{}).Bind(first, custom)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := bound.Bind(second, custom)
	var conflict *ConflictError
	if unchanged != bound || !errors.As(err, &conflict) || conflict.With != first {
		t.Fatalf("contextual shortcut conflict changed owner: %+v, %v", unchanged, err)
	}
}

func TestSourceSelectionTabActionsAreContextual(t *testing.T) {
	defaults := Overrides{}
	for _, sample := range []struct {
		id        string
		modifiers gfx.Modifiers
	}{
		{"source.indent_selection", 0},
		{"source.outdent", gfx.ModifierShift},
	} {
		t.Run(sample.id, func(t *testing.T) {
			action, ok := ParseAction(sample.id)
			if !ok || !slices.Contains(Actions(), action) {
				t.Fatalf("missing source selection action %s", sample.id)
			}
			original := gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: sample.modifiers}
			if got := defaults.Resolve(original, ContextSource); got != action {
				t.Fatalf("Source selection Tab resolved %s", got.ID())
			}
			if got := defaults.Resolve(original, ContextGlobal); got != None {
				t.Fatalf("Source selection Tab leaked into global context: %s", got.ID())
			}
			bound, err := defaults.Bind(action, keymap.Chord{Key: gfx.KeyF5})
			if err != nil || bound.Resolve(original, ContextSource) != None || bound.Resolve(gfx.KeyEvent{Key: gfx.KeyF5}, ContextSource) != action {
				t.Fatalf("Source selection rebind failed: %v", err)
			}
			if restored := bound.Reset(action); restored != defaults {
				t.Fatal("Source selection reset lost default")
			}
		})
	}
}
