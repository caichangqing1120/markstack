package keybindings

import (
	"errors"
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func TestTableMoreActionSupportsDefaultRebindingConflictAndDisable(t *testing.T) {
	defaults := Overrides{}
	if !slices.Contains(Actions(), TableMore) {
		t.Fatal("table more is missing from the settings action list")
	}
	if zh, en, category := TableMore.Labels(); zh != "更多表格操作" || en != "More Table Actions" || category != "table" {
		t.Fatalf("table more action labels=%q, %q, %q", zh, en, category)
	}
	defaultKey := gfx.KeyEvent{Key: gfx.KeyDown, Modifiers: gfx.ModifierAlt}
	if defaults.Resolve(defaultKey, ContextTable) != TableMore || defaults.Resolve(defaultKey, ContextMarkdown) != None {
		t.Fatal("Alt+Down is not scoped to the table")
	}
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'g'}
	bound, err := defaults.Bind(TableMore, custom)
	if err != nil || bound.Resolve(defaultKey, ContextTable) != None || bound.Resolve(gfx.KeyEvent{Text: "g", Modifiers: custom.Modifiers}, ContextTable) != TableMore {
		t.Fatalf("table more rebind did not replace Alt+Down: %+v, %v", bound, err)
	}
	if unchanged, err := bound.Bind(TableMore, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'j'}); err == nil || unchanged != bound {
		t.Fatal("table more accepted an existing table command chord")
	}
	disabled, err := bound.Disable(TableMore)
	if err != nil || disabled.Resolve(defaultKey, ContextTable) != None || disabled.Resolve(gfx.KeyEvent{Text: "g", Modifiers: custom.Modifiers}, ContextTable) != None {
		t.Fatalf("disabled table more still runs: %v", err)
	}
	if restored := disabled.Reset(TableMore); restored != defaults {
		t.Fatal("reset did not restore the default Alt+Down")
	}
	var conflict *ConflictError
	if _, err := defaults.Bind(TableMore, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'j'}); !errors.As(err, &conflict) || conflict.With != TableRowBelow {
		t.Fatalf("table more conflict owner=%v, err=%v", conflict, err)
	}
}
