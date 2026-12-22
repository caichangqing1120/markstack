package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedContextLinkCancelContinuesTyping(t *testing.T) {
	for _, source := range []string{"Alpha beta\n", "> Alpha beta\n", "- Alpha beta\n"} {
		t.Run(source, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextLink))
			if !state.chrome.linkOpen || driver.Snapshot().Focused != linkInputID {
				t.Fatal("link editor did not receive focus")
			}
			state.chrome.linkInput.Editor = text.NewEditor("javascript:alert(1)")
			state.applyLinkBlock()
			if state.session.Current().Text() != source || !state.chrome.linkOpen || state.mode != renderedMode {
				t.Fatalf("invalid link changed source or closed editor: %q", state.session.Current().Text())
			}
			if err := driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if state.chrome.linkOpen || driver.Snapshot().Focused != richInputID || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) {
				t.Fatalf("cancel lost editing focus/selection: focus=%v selection=%+v", driver.Snapshot().Focused, state.rich.input.Selection())
			}
			if err := driver.Type("new"); err != nil {
				t.Fatal(err)
			}
			want := source[:len(source)-5] + "new\n"
			if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
				t.Fatalf("typing after canceled link = %q, want %q, mode=%v", got, want, state.mode)
			}
		})
	}
}

func TestRenderedStructuredContextLinkContinuesTyping(t *testing.T) {
	for _, scenario := range []struct {
		name, source, linked, continued string
	}{
		{"quote", "> Alpha beta\n", "> Alpha [beta](https://example.com)\n", "> Alpha [beta](https://example.com)!\n"},
		{"list", "- Alpha beta\n", "- Alpha [beta](https://example.com)\n", "- Alpha [beta](https://example.com)!\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextLink))
			state.chrome.linkInput.Editor = text.NewEditor("https://example.com")
			state.applyLinkBlock()
			if state.chrome.linkOpen || state.session.Current().Text() != scenario.linked || state.mode != renderedMode || !state.rich.active {
				t.Fatalf("link left rendered edit state: source=%q open=%v active=%v mode=%v", state.session.Current().Text(), state.chrome.linkOpen, state.rich.active, state.mode)
			}
			state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
			if err := driver.Type("!"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != scenario.continued || state.mode != renderedMode {
				t.Fatalf("typing after link = %q, want %q, mode=%v", got, scenario.continued, state.mode)
			}
		})
	}
}

func TestRenderedContextLinkContinuationSaveReopenAndUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "link.md")
	const source = "\xef\xbb\xbf> Alpha beta\r\n\r\nTail **keep**\r\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextLink))
	state.chrome.linkInput.Editor = text.NewEditor("https://example.com")
	state.applyLinkBlock()
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	const continued = "> Alpha [beta](https://example.com)!\r\n\r\nTail **keep**\r\n"
	if got := state.session.Current().Text(); got != continued || state.mode != renderedMode {
		t.Fatalf("link continuation = %q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "\xef\xbb\xbf"+continued {
		t.Fatalf("save = %q, %v", data, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	const linked = "> Alpha [beta](https://example.com)\r\n\r\nTail **keep**\r\n"
	if got := state.session.Current().Text(); got != linked || state.mode != renderedMode {
		t.Fatalf("Undo link continuation = %q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	const original = "> Alpha beta\r\n\r\nTail **keep**\r\n"
	if got := state.session.Current().Text(); got != original || state.mode != renderedMode {
		t.Fatalf("Undo link creation = %q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != linked || state.mode != renderedMode {
		t.Fatalf("Redo link creation = %q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != continued || state.mode != renderedMode {
		t.Fatalf("Redo link continuation = %q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if !state.session.RequestClose(state.session.Active) {
		t.Fatal("saved document did not close")
	}
	state.openFile(path)
	if got := state.session.Current().Text(); got != continued || state.mode != renderedMode {
		t.Fatalf("reopened = %q, mode=%v", got, state.mode)
	}
}

func TestRenderedStructuredContextFormatContinuesTypingBackspace(t *testing.T) {
	for _, scenario := range []struct {
		name, source, formatted, continued string
	}{
		{"quote", "> Alpha beta\n", "> Alpha **beta**\n", "> Alpha **beta!**\n"},
		{"list", "- Alpha beta\n", "- Alpha **beta**\n", "- Alpha **beta!**\n"},
		{"heading", "# Alpha beta\n", "# Alpha **beta**\n", "# Alpha **beta!**\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextBold))
			if state.session.Current().Text() != scenario.formatted || !state.rich.active || driver.Snapshot().Focused != richInputID {
				t.Fatalf("format lost edit position: source=%q active=%v focus=%v", state.session.Current().Text(), state.rich.active, driver.Snapshot().Focused)
			}
			state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
			if err := driver.Type("!"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != scenario.continued || state.mode != renderedMode {
				t.Fatalf("typing after format = %q, want %q, mode=%v", got, scenario.continued, state.mode)
			}
			if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != scenario.formatted || state.mode != renderedMode {
				t.Fatalf("backspace after format = %q, want %q, mode=%v", got, scenario.formatted, state.mode)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode {
				t.Fatal("Undo after structured editing left rendered mode")
			}
		})
	}
}
