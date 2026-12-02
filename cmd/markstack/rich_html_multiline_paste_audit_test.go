package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func simpleHTMLLeafFixture(t *testing.T) (*model, *app.Driver, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "draft.mh")
	const source = "<p>alpha beta</p>"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, htmlLeafRows.At(0))
	if !state.html.active || state.html.input == nil {
		t.Fatal("fixture did not activate editable HTML leaf")
	}
	return state, driver, path
}

func TestRichHTMLMultilinePasteDoesNotFlattenLeaf(t *testing.T) {
	for _, clipboard := range []string{"One\nTwo", "One\r\nTwo"} {
		t.Run(strings.ReplaceAll(clipboard, "\r", "CR"), func(t *testing.T) {
			state, driver, path := simpleHTMLLeafFixture(t)
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			selection := state.html.input.Selection()
			if selection != (text.Range{Start: 6, End: 10}) {
				t.Fatalf("fixture selection: %+v", selection)
			}
			driver.SetClipboard(clipboard)
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			const source = "<p>alpha One</p>\n<p>Two</p>"
			if got := state.session.Current().Text(); got != source || state.mode != renderedMode || state.html.input.Caret() != 3 {
				t.Fatalf("multiline paste=%q message=%q", got, state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, []byte(source)) {
				t.Fatalf("saved paste=%q %v", got, err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != "<p>alpha beta</p>" || state.html.input.Selection() != selection {
				t.Fatalf("atomic paste undo=%q %v", state.session.Current().Text(), err)
			}

		})
	}
}

func TestRichHTMLPlainPasteAndEnterKeepExistingLeafBehavior(t *testing.T) {
	state, driver, _ := simpleHTMLLeafFixture(t)
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("safe")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "<p>alpha safe</p>" {
		t.Fatalf("plain paste changed leaf incorrectly: %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "<p>alpha beta</p>" {
		t.Fatalf("Undo changed leaf incorrectly: %q", got)
	}
	state.html.input.MoveTo(5, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "<p>alpha</p>\n<p> beta</p>" || state.mode != renderedMode {
		t.Fatalf("Enter no longer splits HTML paragraph: %q, mode=%v, message=%q", got, state.mode, state.message)
	}
	if state.html.input.Selection() != (text.Range{}) {
		t.Fatalf("Enter did not place caret in new paragraph: %+v", state.html.input.Selection())
	}
}
