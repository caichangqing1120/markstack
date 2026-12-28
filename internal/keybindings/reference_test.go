package keybindings

import (
	"encoding/json"
	"testing"
)

func TestReferenceShortcutAcrossStylesAndPlatforms(t *testing.T) {
	action, ok := ParseAction("view.pin_reference")
	if !ok {
		t.Fatal("side-by-side command not configurable")
	}
	for _, platform := range []Platform{PlatformDarwin, PlatformOther} {
		restore := UsePlatform(platform)
		for _, style := range Styles() {
			shortcuts := (Overrides{}).WithStyle(style)
			for _, ctx := range []Context{ContextGlobal, ContextMarkdown, ContextRich, ContextSource, ContextTable, ContextCode} {
				if got := shortcuts.Resolve(KeyEvent{Text: "p", Modifiers: primaryFor(platform) | modAlt}, ctx); got != action {
					t.Errorf("style=%v platform=%v context=%v got %v", style, platform, ctx, got.ID())
				}
			}
			if got := shortcuts.Resolve(KeyEvent{Text: "2", Modifiers: primaryFor(platform) | modAlt}, ContextGlobal); got != ViewSplit {
				t.Error("source and preview changed")
			}
		}
		var saved Overrides
		if err := json.Unmarshal([]byte(`{"view.rendered":"primary+alt+p"}`), &saved); err != nil {
			t.Fatal(err)
		}
		if len(saved.Chords(action)) != 0 || saved.Resolve(KeyEvent{Text: "p", Modifiers: primaryFor(platform) | modAlt}, ContextGlobal) != ViewRendered {
			t.Error("an old user binding lost precedence")
		}
		restore()
	}
}
