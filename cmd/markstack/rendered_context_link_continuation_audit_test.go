package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderedContextLinkApplyThenTypePreservesLabelAcrossSaveReopen(t *testing.T) {
	for _, scenario := range []struct{ name, source, linked, want string }{
		{"paragraph", "Alpha beta tail\r\n", "Alpha [beta](https://example.com) tail\r\n", "Alpha [beta](https://example.com)! tail\r\n"},
		{"quote", "> Alpha beta tail\r\n", "> Alpha [beta](https://example.com) tail\r\n", "> Alpha [beta](https://example.com)! tail\r\n"},
		{"list", "- Alpha beta tail\r\n", "- Alpha [beta](https://example.com) tail\r\n", "- Alpha [beta](https://example.com)! tail\r\n"},
		{"standalone", "beta\r\n", "[beta](https://example.com)\r\n", "[beta](https://example.com)!\r\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			directory := t.TempDir()
			t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(directory, "recovery.json"))
			t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(directory, "session.json"))
			path := filepath.Join(directory, "link.md")
			if err := os.WriteFile(path, []byte("\xef\xbb\xbf"+scenario.source), 0600); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			state.openFile(path)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			start := strings.Index(state.rich.input.String(), "beta")
			if start < 0 {
				t.Fatal("fixture has no editable beta")
			}
			if err := driver.SelectText(start, start+4); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextLink))
			if err := driver.Type("https://example.com"); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, linkApplyID)
			if got := state.session.Current().Text(); got != scenario.linked || !state.rich.active || state.mode != renderedMode {
				t.Fatalf("link application = %q, want %q, mode=%v active=%v", got, scenario.linked, state.mode, state.rich.active)
			}
			if err := driver.Type("!"); err != nil {
				t.Fatal(err)
			}
			actual := state.session.Current().Text()
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			reopened := newModel()
			reopened.openFile(path)
			if saved, err := os.ReadFile(path); err != nil || string(saved) != "\xef\xbb\xbf"+actual || reopened.session.Current().Text() != actual {
				t.Fatalf("round trip changed source: buffer=%q saved=%q reopened=%q error=%v", actual, saved, reopened.session.Current().Text(), err)
			}
			if actual != scenario.want || state.mode != renderedMode {
				t.Fatalf("after link apply, typing replaced linked label: buffer=%q, want %q; focus=%v, selection=%+v", actual, scenario.want, driver.Snapshot().Focused, state.rich.input.Selection())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.linked {
				t.Fatalf("Undo typing = %q, error=%v", state.session.Current().Text(), err)
			}
			if err := driver.Type("?"); err != nil {
				t.Fatal(err)
			}
			if got, want := state.session.Current().Text(), strings.Replace(scenario.want, "!", "?", 1); got != want {
				t.Fatalf("typing after Undo = %q, want %q", got, want)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.linked {
				t.Fatalf("Undo replacement typing = %q, error=%v", state.session.Current().Text(), err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.source {
				t.Fatalf("Undo link = %q, error=%v", state.session.Current().Text(), err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil || state.session.Current().Text() != scenario.linked {
				t.Fatalf("Redo link = %q, error=%v", state.session.Current().Text(), err)
			}
			if err := driver.Type("!"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != scenario.want || state.mode != renderedMode {
				t.Fatalf("typing after Redo link = %q, want %q, mode=%v", got, scenario.want, state.mode)
			}
		})
	}
}
