package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func TestRenderedContextNestedBoldLinkContinuesOutsideLabel(t *testing.T) {
	keyboardAuditEnvironment(t)
	path := filepath.Join(t.TempDir(), "nested.md")
	const source = "\xef\xbb\xbf# Notes\r\n\r\nAlpha **beta** tail\r\n\r\nKeep **untouched**\r\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextLink))
	if err := driver.Type("https://example.com"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, linkApplyID)
	const linked = "# Notes\r\n\r\nAlpha **[beta](https://example.com)** tail\r\n\r\nKeep **untouched**\r\n"
	if got := state.session.Current().Text(); got != linked || state.mode != renderedMode {
		t.Fatalf("nested link = %q, want %q, mode=%v", got, linked, state.mode)
	}
	if selection := state.rich.input.Selection(); selection != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("link changed visible selection: %+v", selection)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	const want = "# Notes\r\n\r\nAlpha **[beta](https://example.com)!** tail\r\n\r\nKeep **untouched**\r\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("direct typing after nested link = %q, want %q, mode=%v", got, want, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || string(saved) != "\xef\xbb\xbf"+want {
		t.Fatalf("nested link save = %q, %v", saved, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != linked {
		t.Fatalf("Undo typing = %q, %v", state.session.Current().Text(), err)
	}
	if err := driver.Type("?"); err != nil {
		t.Fatal(err)
	}
	const alternative = "# Notes\r\n\r\nAlpha **[beta](https://example.com)?** tail\r\n\r\nKeep **untouched**\r\n"
	if got := state.session.Current().Text(); got != alternative {
		t.Fatalf("typing after Undo = %q, want %q", got, alternative)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != linked {
		t.Fatalf("Undo replacement = %q, %v", state.session.Current().Text(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source[3:] {
		t.Fatalf("Undo link = %q, %v", state.session.Current().Text(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil || state.session.Current().Text() != linked {
		t.Fatalf("Redo link = %q, %v", state.session.Current().Text(), err)
	}
	if err := driver.Type("!"); err != nil || state.session.Current().Text() != want {
		t.Fatalf("typing after Redo link = %q, %v", state.session.Current().Text(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if !state.session.RequestClose(state.session.Active) || !state.openFile(path) || state.session.Current().Text() != want || state.mode != renderedMode {
		t.Fatalf("nested link reopen = %q, mode=%v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedContextLinkPasteContinuation(t *testing.T) {
	for _, scenario := range []struct{ name, source, linked, want string }{
		{"plain", "Alpha beta tail\n", "Alpha [beta](https://example.com) tail\n", "Alpha [beta](https://example.com)! tail\n"},
		{"nested bold", "Alpha **beta** tail\n", "Alpha **[beta](https://example.com)** tail\n", "Alpha **[beta](https://example.com)!** tail\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := linkedContextAuditFixture(t, scenario.source)
			if got := state.session.Current().Text(); got != scenario.linked {
				t.Fatalf("link setup = %q, want %q", got, scenario.linked)
			}
			driver.SetClipboard("!")
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != scenario.want || state.mode != renderedMode {
				t.Fatalf("single-line paste after link = %q, want %q, mode=%v", got, scenario.want, state.mode)
			}
		})
	}
}

func TestRenderedContextLinkMultilinePasteUndoKeepsContinuation(t *testing.T) {
	for _, scenario := range []struct{ name, source, linked, want string }{
		{"plain", "Alpha beta tail\n", "Alpha [beta](https://example.com) tail\n", "Alpha [beta](https://example.com)! tail\n"},
		{"nested bold", "Alpha **beta** tail\n", "Alpha **[beta](https://example.com)** tail\n", "Alpha **[beta](https://example.com)!** tail\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := linkedContextAuditFixture(t, scenario.source)
			driver.SetClipboard("unsafe\ntext")
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got == scenario.linked || !strings.Contains(got, "unsafe\ntext") || state.mode != renderedMode {
				t.Fatalf("multiline paste failed: %q (%s)", got, state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.linked {
				t.Fatal("multiline paste did not undo atomically")
			}

			if err := driver.Type("!"); err != nil || state.session.Current().Text() != scenario.want {
				t.Fatalf("typing after paste Undo = %q, want %q, error=%v", state.session.Current().Text(), scenario.want, err)
			}
		})
	}
}

func TestRenderedContextLinkExplicitReselectionCanReplaceLabel(t *testing.T) {
	for _, scenario := range []struct{ name, source, want string }{
		{"plain", "Alpha beta tail\n", "Alpha [new](https://example.com) tail\n"},
		{"nested bold", "Alpha **beta** tail\n", "Alpha **[new](https://example.com)** tail\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := linkedContextAuditFixture(t, scenario.source)
			if err := driver.SelectText(0, 0); err != nil {
				t.Fatal(err)
			}
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			driver.SetClipboard("new")
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != scenario.want || state.mode != renderedMode {
				t.Fatalf("explicit label replacement = %q, want %q, mode=%v", got, scenario.want, state.mode)
			}
		})
	}
}

func linkedContextAuditFixture(t *testing.T, source string) (*model, *app.Driver) {
	t.Helper()
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextLink))
	if err := driver.Type("https://example.com"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, linkApplyID)
	return state, driver
}
