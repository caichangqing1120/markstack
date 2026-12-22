package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestMBSupplementQuotePasteSplitAndHistory(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		t.Run(strings.ReplaceAll(nl, "\r", "CR"), func(t *testing.T) {
			state, driver := testDriver(t)
			source := strings.ReplaceAll("> abcd\n> second\n\nTail\n", "\n", nl)
			filename := filepath.Join(t.TempDir(), "quote.md")
			if err := os.WriteFile(filename, []byte("\ufeff"+source), 0600); err != nil {
				t.Fatal(err)
			}
			state.openFile(filename)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if !state.rich.active {
				t.Fatal("multiline quote not editable")
			}
			state.rich.input.MoveTo(2, false)
			if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "X\n\nY"}); err != nil {
				t.Fatal(err)
			}
			pasted := strings.ReplaceAll("> abX\n> \n> Ycd\n> second\n\nTail\n", "\n", nl)
			if state.session.Current().Text() != pasted || !state.rich.active {
				t.Fatalf("paste %q active=%v message=%s", state.session.Current().Text(), state.rich.active, state.message)
			}
			if err := driver.Type("Q"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(state.session.Current().Text(), "> YQcd") {
				t.Fatalf("continued typing %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != pasted {
				t.Fatal("typing undo")
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			split := strings.ReplaceAll("> abX\n> \n> Y\n> cd\n> second\n\nTail\n", "\n", nl)
			if state.session.Current().Text() != split || !state.rich.active {
				t.Fatalf("split %q active=%v message=%s", state.session.Current().Text(), state.rich.active, state.message)
			}
			for _, want := range []string{pasted, source} {
				if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
					t.Fatal(err)
				}
				if state.session.Current().Text() != want || !state.rich.active {
					t.Fatalf("undo %q active=%v", state.session.Current().Text(), state.rich.active)
				}
			}
			for _, want := range []string{pasted, split} {
				if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
					t.Fatal(err)
				}
				if state.session.Current().Text() != want || !state.rich.active {
					t.Fatalf("redo %q active=%v", state.session.Current().Text(), state.rich.active)
				}
			}
		})
	}
}

func TestMBSupplementAtomicCutDeleteAndUndo(t *testing.T) {
	for _, body := range []string{"---", "<!-- keep opaque -->", "<div>opaque</div>", "```mermaid\ngraph TD; A-->B\n```"} {
		for _, cut := range []bool{false, true} {
			t.Run(body+string(rune('0'+boolInt(cut))), func(t *testing.T) {
				state, driver, filename, original := renderedSourceCollisionFixture(t, "Left\n\n"+body+"\n\nTail\n", false, 740)
				if cut && !strings.Contains(body, "mermaid") {
					openRenderedContextForTest(t, state, driver, renderedRows.At(1))
					clickID(t, driver, renderedContextItems.At(renderedContextCut))
					if !strings.Contains(driver.Clipboard(), strings.ReplaceAll(body, "\n", "\r\n")) {
						t.Fatalf("cut lost raw card: %q", driver.Clipboard())
					}
				} else {
					result := state.onKey(gfx.KeyEvent{Target: renderedRows.At(1), Key: gfx.KeySpace})
					if !result.Handled || !state.selection.active || state.selection.sourceSelection.Card < 0 {
						t.Fatal("Space did not select the source card")
					}
					state.focusRequest = result.Focus
					state.invalidator.Invalidate()
					if err := driver.Pump(); err != nil {
						t.Fatal(err)
					}
					if cut {
						if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
							t.Fatal(err)
						}
					} else if err := driver.Key(gfx.KeyDelete, 0); err != nil {
						t.Fatal(err)
					}
				}
				deleted := state.session.Current().Text()
				if strings.Contains(deleted, body) || state.mode != renderedMode {
					t.Fatalf("card delete %q message=%q", deleted, state.message)
				}
				for cycle := 0; cycle < 2; cycle++ {
					if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
						t.Fatal(err)
					}
					expectRenderedCollisionSave(t, state, driver, filename, original)
					if !state.selection.active || state.mode != renderedMode {
						t.Fatalf("undo lost atomic selection: active=%v mode=%v", state.selection.active, state.mode)
					}
					if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
						t.Fatal(err)
					}
					if state.session.Current().Text() != deleted || state.mode != renderedMode {
						t.Fatal("card redo")
					}
				}
			})
		}
	}
}

func TestMBSupplementIndentKeepsMultilineDescendants(t *testing.T) {
	for _, child := range []string{"  - child\n    continuation", "  - child\n\n    second paragraph"} {
		t.Run(child, func(t *testing.T) {
			source := "- A\n- B\n" + child + "\n- D\n\nTail\n"
			state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 740)
			clickID(t, driver, renderedRows.At(1))
			if err := driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
			want := strings.ReplaceAll("- A\n  - B\n  "+strings.ReplaceAll(child, "\n", "\n  ")+"\n- D\n\nTail\n", "\n", "\r\n")
			// Blank lines remain byte-identical rather than gaining indentation.
			want = strings.ReplaceAll(want, "\r\n  \r\n", "\r\n\r\n")
			if state.session.Current().Text() != want || !state.rich.active {
				t.Fatalf("indent %q message=%q", state.session.Current().Text(), state.message)
			}
			if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != strings.ReplaceAll(source, "\n", "\r\n") {
				t.Fatalf("outdent %q", state.session.Current().Text())
			}
			for _, want := range []string{want, strings.ReplaceAll(source, "\n", "\r\n")} {
				if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
					t.Fatal(err)
				}
				if state.session.Current().Text() != want {
					t.Fatal("indent undo")
				}
			}
			expectRenderedCollisionSave(t, state, driver, filename, original)
		})
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestMBSupplementSeparatedEmptyListExitBackspaceUndo(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "First\n\n- \n\nTail\n", false, 740)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.virtual || state.rich.block.Kind != markdownedit.Paragraph {
		t.Fatal("empty list did not exit into a paragraph")
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if state.rich.block.Kind != markdownedit.ListItem || state.mode != renderedMode {
		t.Fatal("Backspace did not undo the list exit")
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
}

func TestMBSupplementPartialReadonlyRangeIsProtected(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Left\n\n<div>opaque</div>\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(2, false)
	state.selectRendered(1)
	state.selection.lastOffset = 3
	blocks := markdownedit.Parse([]byte(source))
	state.selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	before := state.selection.sourceSelection
	if state.renderedSelectionEditSafe(state.selection, "") {
		t.Fatal("partial readonly selection allowed")
	}
	state.applyRenderedSelectionCommand("", false)
	if state.session.Current().Text() != source || state.selection.sourceSelection != before {
		t.Fatal("partial deletion changed source or selection")
	}
}

func TestMBSupplementPartialProjectionDoesNotSelectHiddenRawRows(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\n<script>\nalpha\n\nbeta\n</script>\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	state.selectRendered(1)
	if state.renderedSelectionEditSafe(state.selection, "") {
		t.Fatal("partial projected row silently expanded to whole raw block")
	}
	state.applyRenderedSelectionCommand("", false)
	if state.session.Current().Text() != source {
		t.Fatal("partial card projection changed source")
	}
}

func TestMBSupplementTrailingEmptyQuoteRemainsEditable(t *testing.T) {
	state, driver := testDriver(t)
	const source = "> first\n> second\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || !state.rich.virtual || state.rich.block.Kind != markdownedit.Quote {
		t.Fatalf("trailing quote has no virtual target: %q (%s)", state.session.Current().Text(), state.message)
	}
	if err := driver.Type("third"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.session.Current().Text(), "> second\n> third") {
		t.Fatalf("quote typing=%q (%s)", state.session.Current().Text(), state.message)
	}
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
	}
	if state.session.Current().Text() != source {
		t.Fatal("trailing quote edits did not undo")
	}
}
