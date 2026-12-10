package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedReadOnlyContextCopyShortcutMatchesEnabledCopy(t *testing.T) {
	for _, scenario := range []struct {
		name, source, want string
		cell               bool
	}{
		{"uneditable linked table cell", "| A | B |\n| --- | --- |\n| [link](https://example.com) | plain |\n", "link", true},
		{"uneditable hard-break block", "First\n\nAlpha **bold**  \ncontinued &amp;\n", "Alpha bold\ncontinued &", false},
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

func TestRenderedSoftBreakEntityBlockUsesNativeSelectedCopy(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	const source = "First\n\nAlpha **bold**\ncontinued &amp;\n"
	const visible = "Alpha bold\ncontinued &"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.active || state.rich.input == nil || state.rich.input.String() != visible || !state.rich.block.Editable {
		t.Fatal("encoded soft-break text did not retain its editable native projection")
	}
	state.rich.input.SetSelection(text.Range{End: state.rich.input.RuneCount()})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	hit := contextMenuHit(t, driver, richInputID)
	if err := driver.ClickButton(hit.X+20, hit.Y+10, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	copyEnabled := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextCopy) && !hit.Disabled {
			copyEnabled = true
		}
	}
	if !state.renderedContext.open || !copyEnabled {
		t.Fatal("selected editable soft-break text did not enable Copy")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if driver.Clipboard() != visible || state.session.Current().Text() != source {
		t.Fatalf("copy changed source or visible text: %q", driver.Clipboard())
	}
}
