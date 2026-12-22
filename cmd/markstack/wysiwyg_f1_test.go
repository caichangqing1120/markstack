package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

// Exercise the view contract before replacing its implementation. Every
// fixture carries BOM/CRLF and an untouched tail, checked by the save helper.
func TestF1ViewHistoryRoundTrip(t *testing.T) {
	for _, scenario := range []string{"virtual", "list-exit", "format", "cross-block", "backspace"} {
		for _, route := range []string{"direct", "modes", "tabs"} {
			t.Run(scenario+"/"+route, func(t *testing.T) {
				source := "abcd\n\nTail **keep** &amp; <!-- opaque -->\n"
				if scenario == "list-exit" {
					source = "- abcd\n\nTail **keep** &amp; <!-- opaque -->\n"
				}
				state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 1200)
				clickID(t, driver, renderedRows.At(0))
				switch scenario {
				case "virtual", "list-exit":
					state.rich.input.MoveTo(4, false)
					if err := driver.Key(gfx.KeyEnter, 0); err != nil {
						t.Fatal(err)
					}
					if scenario == "list-exit" {
						if err := driver.Key(gfx.KeyEnter, 0); err != nil {
							t.Fatal(err)
						}
					}
				case "format":
					state.runFormat(cmdBold)
					if err := driver.Pump(); err != nil {
						t.Fatal(err)
					}
				case "cross-block":
					state.rich.input.MoveTo(2, false)
					if err := driver.Key(gfx.KeyEnter, 0); err != nil {
						t.Fatal(err)
					}
				case "backspace":
					state.rich.input.MoveTo(4, false)
					if err := driver.Key(gfx.KeyEnter, 0); err != nil {
						t.Fatal(err)
					}
					if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
						t.Fatal(err)
					}
				}
				current := state.session.Current()
				final := current.Text()
				if route == "modes" {
					clickID(t, driver, editModeID)
					clickID(t, driver, splitModeID)
					clickID(t, driver, renderedModeID)
				} else if route == "tabs" {
					active := state.session.Active
					state.session.NewDocument()
					state.resetDocumentView()
					state.session.Active = active
					state.resetDocumentView()
					if err := driver.Pump(); err != nil {
						t.Fatal(err)
					}
				}
				if scenario == "backspace" {
					// Backspace is the inverse of the split, with its own redo boundary.
					if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(current.Text(), "abcd\r\n\r\n") {
						t.Fatal("Backspace lost split redo")
					}
					if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
						t.Fatal(err)
					}
				} else {
					count := 1
					if scenario == "list-exit" {
						count = 2
					}
					for range count {
						if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
							t.Fatal(err)
						}
					}
					expectRenderedCollisionSave(t, state, driver, filename, original)
					for range count {
						if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
							t.Fatal(err)
						}
					}
				}
				if current.Text() != final || state.mode != renderedMode {
					t.Fatalf("round trip: %q, want %q", current.Text(), final)
				}
			})
		}
	}
}

// Discarded projection editors are never the authority for document Undo.
func TestF1DiscardedInputCannotRewriteNativeUndo(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "abcd\n", false, 1200)
	clickID(t, driver, renderedRows.At(0))
	for _, ch := range "XYZ" {
		if err := driver.Type(string(ch)); err != nil {
			t.Fatal(err)
		}
	}
	current := state.session.Current()
	// Replacing the view removes all its native text history. The document still
	// owns one coalesced source unit with exact CRLF/BOM bytes.
	state.rich.input.ClearHistory()
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if current.Text() != "abcdXYZ\r\n" {
		t.Fatalf("redo depended on discarded input: %q", current.Text())
	}
}

func TestF1FormattedMultilinePasteUsesCommand(t *testing.T) {
	for _, source := range []string{"before **bold** after\n\nTail untouched\n", "- [ ] before **bold** after\n\nTail untouched\n", "> before **bold** after\n\nTail untouched\n"} {
		t.Run(source, func(t *testing.T) {
			state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 1200)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(8, false)
			driver.SetClipboard("one\ntwo")
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			current := state.session.Current()
			if current.Text() == string(original[3:]) || !strings.Contains(current.Text(), "one\r\n") || strings.Contains(strings.ReplaceAll(current.Text(), "\r\n", ""), "\n") {
				t.Fatalf("formatted paste was refused or damaged CRLF: %q (%s)", current.Text(), state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			expectRenderedCollisionSave(t, state, driver, filename, original)
		})
	}
}

func TestF1ContextParagraphSupportsLaterListItem(t *testing.T) {
	state, driver, _, _ := renderedSourceCollisionFixture(t, "- first\n- second\n\nTail\n", false, 1200)
	clickID(t, driver, renderedRows.At(1))
	openRenderedContextForTest(t, state, driver, richInputID)
	if !state.renderedContextCanParagraph(state.renderedContext) {
		t.Fatal("later list item still has legacy paragraph refusal")
	}
}

func TestF1ContextCodePasteNormalizesCRLF(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "```go\nbody\n```\n\nTail\n", false, 1200)
	activateHistorySpecial(t, state, driver, "fence")
	state.codeBlock.input.MoveTo(0, false)
	openRenderedContextForTest(t, state, driver, codeInputID)
	state.codeBlock.input.MoveTo(0, false)
	state.renderedContext.selection = state.codeBlock.input.Selection()
	driver.SetClipboard("one\r\ntwo\r\n")
	performSpecialContextAction(state, state.renderedContext, renderedContextPaste)
	if !strings.Contains(state.session.Current().Text(), "one\r\ntwo\r\nbody") {
		t.Fatalf("context paste used old raw preflight: %q (%s)", state.session.Current().Text(), state.message)
	}
	state.closeRenderedContextMenu()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
}

func TestF1FormatShortcutFindsNativeTarget(t *testing.T) {
	state, _, _, _ := renderedSourceCollisionFixture(t, "abcd\n", false, 1200)
	current := state.session.Current()
	current.Editor.MoveTo(2, false)
	state.deactivateRenderedView(current)
	state.runFormat(cmdHeading2)
	if current.Text() != "## abcd\r\n" {
		t.Fatalf("format still requires an active projection: %q (%s)", current.Text(), state.message)
	}
}

func TestF1StyledCellUIUsesNativePatches(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "| A | B |\n| --- | --- |\n| **bold** | keep &amp; raw |\n\nTail\n", false, 1200)
	clickID(t, driver, renderedTableCells.At(2))
	if !state.table.active || state.table.input.String() != "bold" {
		t.Fatalf("styled cell remained opaque: %+v", state.sourceLocation)
	}
	state.table.input.MoveTo(2, false)
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.session.Current().Text(), "**boXld** | keep &amp; raw") {
		t.Fatalf("styled cell did not commit: %q (%s)", state.session.Current().Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if state.table.input == nil || state.table.input.String() != "boXld" || state.table.input.Caret() != 3 {
		t.Fatal("styled cell redo lost source/visible coordinates")
	}
}

func TestF1OpaqueCellHasExactSourceAction(t *testing.T) {
	state, driver, _, original := renderedSourceCollisionFixture(t, "| A |\n| --- |\n| <widget>opaque</widget> |\n", false, 1200)
	current := state.session.Current()
	clickID(t, driver, renderedTableCells.At(1))
	if state.table.active || state.mode != renderedMode || current.Text() != string(original[3:]) || state.sourceLocation == nil {
		t.Fatal("opaque cell lost raw bytes or its source action")
	}
	at := strings.Index(current.Text(), "<widget>")
	if state.sourceLocation.selection.Anchor != at {
		t.Fatalf("raw-cell action points to %d, want %d", state.sourceLocation.selection.Anchor, at)
	}
	clickID(t, driver, sourceLocationOpenID)
	if state.mode != editMode || current.Editor.ByteOffset(current.Editor.Selection().Start) != at {
		t.Fatal("source action did not open the exact raw-cell byte")
	}
}

func TestF1ImagePasteRepairsFormattedSelection(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "a **bc** d\n\nTail\n", false, 1200)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 3, End: 6})
	if err := driver.SetClipboardImage(imagePNG(t, 2, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	current := state.session.Current()
	if !strings.Contains(current.Text(), "![图片](") || !strings.Contains(current.Text(), "a **b**") {
		t.Fatalf("image paste did not repair style boundary: %q (%s)", current.Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
}

func TestF1BackgroundMultilineBlockFormat(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "Alpha  \ncontinued\n\nTail\n", false, 1200)
	current := state.session.Current()
	current.Editor.MoveTo(2, false)
	state.runFormat(cmdHeading2)
	if !strings.Contains(current.Text(), "## Alpha  \r\n## continued") || !strings.HasSuffix(current.Text(), "\r\n\r\nTail\r\n") {
		t.Fatalf("background text command refused or damaged tail: %q (%s)", current.Text(), state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
}

func TestF1SyntheticCellSourceActionUsesPhysicalRow(t *testing.T) {
	state, driver, _, _ := renderedSourceCollisionFixture(t, "# Head\n\n| A | B | C |\n| --- | --- | --- |\n| one | two |\n", false, 1200)
	source := state.session.Current().Text()
	clickID(t, driver, renderedTableCells.At(5))
	row := strings.Index(source, "| one")
	if state.sourceLocation == nil || state.sourceLocation.selection.Anchor != row {
		t.Fatalf("synthetic source action=%+v, want row byte %d", state.sourceLocation, row)
	}
	clickID(t, driver, sourceLocationOpenID)
	if state.session.Current().Editor.ByteOffset(state.session.Current().Editor.Selection().Start) != row {
		t.Fatal("source action did not open the missing cell's physical row")
	}
}

func TestF1StyledTaskToggleRestoresVisibleAndNativeSelection(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "- [ ] before **bold**\n\nTail\n", false, 1200)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 8, End: 10})
	state.toggleTaskAt(0)
	if !strings.HasPrefix(state.session.Current().Text(), "- [x]") {
		t.Fatal("styled checkbox did not toggle")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
	if !state.rich.active || state.rich.input.Selection() != (text.Range{Start: 8, End: 10}) {
		t.Fatal("checkbox Undo lost the formatted visible selection")
	}
	current := state.session.Current()
	at := strings.Index(current.Text(), "bold") + 1
	if current.Editor.ByteOffset(current.Editor.Selection().Start) != at || current.Editor.ByteOffset(current.Editor.Selection().End) != at+2 {
		t.Fatalf("checkbox native selection=%+v", current.Editor.Selection())
	}
}
