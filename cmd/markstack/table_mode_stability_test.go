package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedTableLiteralWhitespaceAndPipe(t *testing.T) {
	original := []byte("\xef\xbb\xbf| A | B |\r\n| --- | --- |\r\n| old | value |\r\n\r\nTail.\r\n")
	for _, value := range []string{" ", "|", "\n"} {
		t.Run(value, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "table.md")
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(2))
			if value == "\n" {
				if err := driver.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
					t.Fatal(err)
				}
			} else if err := driver.Type(value); err != nil {
				t.Fatal(err)
			}
			encoded := map[string]string{" ": "&#32;", "|": "\\|", "\n": "<br>"}[value]
			want := strings.Replace(string(original[3:]), "old", "old"+encoded, 1)
			if state.mode != renderedMode || !state.table.active || state.table.input.String() != "old"+value || state.session.Current().Text() != want {
				t.Fatalf("literal cell: %q %q", state.session.Current().Text(), state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)) {
				t.Fatalf("save %q %v", saved, err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != string(original[3:]) {
				t.Fatal("Undo lost bytes")
			}
		})
	}
}

func TestTableUnmappedGapRequestsManualSourceWithoutSwitching(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Head\n\n| A |\n| --- |\n| old |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	result := focusMarkdownGap(state, state.session.Current(), len("# He"))
	if state.mode != renderedMode || result.Focus == sourceID || state.session.Current().Text() != source || state.message == "" && state.sourceLocation == nil && !state.rich.active {
		t.Fatalf("unmapped table gap switched modes or changed source: mode=%v focus=%v source=%q message=%q", state.mode, result.Focus, state.session.Current().Text(), state.message)
	}
}

func TestUneditableTableCellDoesNotMoveHiddenSourceCaret(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Head\n\n| A |\n| --- |\n| old |\n")
	clickID(t, driver, renderedModeID)
	current := state.session.Current()
	current.Editor.MoveTo(2, false)
	before := current.Editor.Selection()
	result := tableCellEditUnavailable(state, 0, 0)
	if state.mode != renderedMode || result.Focus == sourceID || current.Editor.Selection() != before {
		t.Fatalf("uneditable cell moved hidden source caret: mode=%v before=%+v after=%+v", state.mode, before, current.Editor.Selection())
	}
}

func TestUneditableTableCellDoesNotLeavePriorParagraphActive(t *testing.T) {
	const source = "Lead.\n\n| A | B |\n| --- | --- |\n| old | value |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.active {
		t.Fatal("prior paragraph was not active")
	}
	before := state.session.Current().Editor.Selection()
	tableCellEditUnavailable(state, 0, 0)
	if state.mode != renderedMode || state.rich.active || state.table.active || state.session.Current().Editor.Selection() != before || state.message == "" && state.sourceLocation == nil && !state.rich.active {
		t.Fatalf("uneditable cell retained a hidden editor: mode=%v rich=%v table=%v message=%q", state.mode, state.rich.active, state.table.active, state.message)
	}
}
