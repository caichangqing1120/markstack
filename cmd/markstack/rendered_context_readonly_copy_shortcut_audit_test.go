package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedReadOnlyContextCopyShortcutMatchesEnabledCopy(t *testing.T) {
	for _, scenario := range []struct {
		name, source, want string
		cell               bool
	}{
		{"uneditable linked table cell", "| A | B |\n| --- | --- |\n| [link](https://example.com) | plain |\n", "link", true},
		{"uneditable multiline block", "First\n\nAlpha **bold**\ncontinued &amp;\n", "Alpha bold\ncontinued &", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			keyboardAuditEnvironment(t)
			state, driver := testDriver(t)
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			var hit gfx.Rect
			if scenario.cell {
				hit = contextMenuHit(t, driver, renderedTableCells.At(2))
			} else {
				clickID(t, driver, renderedRows.At(0))
				hit = contextMenuHit(t, driver, renderedRows.At(1))
			}
			x, y := hit.X+hit.Width-4, hit.Y+hit.Height/2
			if !scenario.cell {
				x = hit.X + min(hit.Width/4, 100)
				y = hit.Y + min(hit.Height/2, 12)
			}
			if err := driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			copyEnabled := false
			for _, menuHit := range driver.Snapshot().Hits {
				if menuHit.ID == renderedContextItems.At(renderedContextCopy) && !menuHit.Disabled {
					copyEnabled = true
				}
			}
			if !state.renderedContext.open || !copyEnabled {
				t.Fatalf("fixture needs enabled read-only Copy: open=%v target=%v", state.renderedContext.open, state.renderedContext.target)
			}
			driver.SetClipboard("sentinel")
			if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
				t.Fatal(err)
			}
			if got := driver.Clipboard(); got != scenario.want || state.session.Current().Text() != scenario.source || state.mode != renderedMode {
				t.Fatalf("visible Copy shortcut yielded %q, want %q; source=%q mode=%v", got, scenario.want, state.session.Current().Text(), state.mode)
			}
		})
	}
}
