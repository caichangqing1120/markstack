package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
)

func TestH47TableCellSelectionFormatCapsuleAndShortcuts(t *testing.T) {
	state, driver := testDriver(t)
	doc := state.session.Current()
	initial := "| Col A | Col B |\n| --- | --- |\n| hello world | tail |\n"
	doc.Replace(initial)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if !state.table.active || driver.Snapshot().Focused != tableInputID {
		t.Fatalf("expected table cell focused, active=%v focused=%v", state.table.active, driver.Snapshot().Focused)
	}

	// Select "hello" inside the cell
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Verify selection format capsule renders with inline buttons, WITHOUT H1-H3 headings or color buttons.
	if !m3HasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatal("expected selection format capsule Bold button to appear for table cell selection")
	}
	if m3HasHit(driver, selectionHeadingButtons.At(0)) {
		t.Fatal("heading buttons (H1-H3) must be hidden in table cell selection capsule")
	}
	if m3HasHit(driver, selectionColorButtons.At(0)) {
		t.Fatal("color buttons must be hidden in table cell selection capsule")
	}

	undoTable := func(t *testing.T) {
		t.Helper()
		if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo}); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}

	// Test every format capsule button + single-step Undo + tableInputID focus retention.
	formatCases := []struct {
		name      string
		buttonIdx int
		wantSub   string
	}{
		{"bold", 0, "| **hello** world |"},
		{"italic", 1, "| *hello* world |"},
		{"underline", 2, "| <u>hello</u> world |"},
		{"strike", 3, "| ~~hello~~ world |"},
		{"code", 4, "| `hello` world |"},
		{"highlight", 5, "| ==hello== world |"},
	}

	for _, tc := range formatCases {
		t.Run("capsule_"+tc.name, func(t *testing.T) {
			if err := driver.SelectText(0, 5); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, selectionFormatButtons.At(tc.buttonIdx))
			if got := doc.Text(); !strings.Contains(got, tc.wantSub) {
				t.Fatalf("%s: got %q, want substring %q", tc.name, got, tc.wantSub)
			}
			if !state.table.active || driver.Snapshot().Focused != tableInputID {
				t.Fatalf("%s: tableInputID lost focus (active=%v focused=%v)", tc.name, state.table.active, driver.Snapshot().Focused)
			}
			// Verify valid GFM table structure after edit
			blocks := markdownedit.Parse([]byte(doc.Text()))
			if len(blocks) != 1 || blocks[0].Kind != markdownedit.Table || len(blocks[0].Cells) != 4 {
				t.Fatalf("%s: table structure broken: %+v", tc.name, blocks)
			}

			// Clear formatting via capsule Clear button (index 7)
			if err := driver.SelectText(0, 5); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, selectionFormatButtons.At(7))
			if got := doc.Text(); got != initial {
				t.Fatalf("%s clear: got %q, want %q", tc.name, got, initial)
			}
			// Undo clear -> returns formatted, then Undo format -> returns initial
			undoTable(t)
			if got := doc.Text(); !strings.Contains(got, tc.wantSub) {
				t.Fatalf("%s undo clear: got %q, want substring %q", tc.name, got, tc.wantSub)
			}
			undoTable(t)
			if got := doc.Text(); got != initial {
				t.Fatalf("%s single-step undo: got %q, want %q", tc.name, got, initial)
			}
			if !state.table.active || driver.Snapshot().Focused != tableInputID {
				t.Fatalf("%s undo: tableInputID lost focus", tc.name)
			}
		})
	}

	// Test Link with pipe character escaping via clipboard + capsule Link button (index 6)
	if err := app.SetClipboardText("https://example.com/a|b"); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, selectionFormatButtons.At(6))
	if got := doc.Text(); !strings.Contains(got, `[hello](https://example.com/a\|b)`) {
		t.Fatalf("table cell link failed: got %q", got)
	}
	if !state.table.active || driver.Snapshot().Focused != tableInputID {
		t.Fatalf("table cell link lost focus: active=%v focused=%v", state.table.active, driver.Snapshot().Focused)
	}
	// Single-step Undo restores initial
	undoTable(t)
	if got := doc.Text(); got != initial {
		t.Fatalf("undo table cell link: got %q, want %q", got, initial)
	}

	// Test interactive Link popover when clipboard has no URL
	_ = app.SetClipboardText("plain text not a url")
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Chord(primaryModifier(), "k"); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.linkOpen || driver.Snapshot().Focused != linkInputID {
		t.Fatalf("Cmd+K in table cell should open link popover: open=%v focused=%v", state.chrome.linkOpen, driver.Snapshot().Focused)
	}
	if err := driver.Type("https://markstack.dev/doc?q=x|y"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); !strings.Contains(got, `[hello](https://markstack.dev/doc?q=x\|y)`) {
		t.Fatalf("interactive table cell link failed: got %q", got)
	}
	if state.chrome.linkOpen || !state.table.active || driver.Snapshot().Focused != tableInputID {
		t.Fatalf("interactive link should dismiss and return focus to tableInputID: open=%v active=%v focused=%v", state.chrome.linkOpen, state.table.active, driver.Snapshot().Focused)
	}
	undoTable(t)
	if got := doc.Text(); got != initial {
		t.Fatalf("undo interactive link: got %q, want %q", got, initial)
	}

	// Test keyboard shortcuts directly in tableInputID: Primary+B, Primary+I, Primary+U, Primary+`, Primary+\
	for _, sc := range []struct {
		key     string
		wantSub string
	}{
		{"b", "| **hello** world |"},
		{"i", "| *hello* world |"},
		{"u", "| <u>hello</u> world |"},
		{"`", "| `hello` world |"},
	} {
		if err := driver.SelectText(0, 5); err != nil {
			t.Fatal(err)
		}
		if err := driver.Chord(primaryModifier(), sc.key); err != nil {
			t.Fatal(err)
		}
		if got := doc.Text(); !strings.Contains(got, sc.wantSub) {
			t.Fatalf("Primary+%s got %q, want %q", sc.key, got, sc.wantSub)
		}
		if !state.table.active || driver.Snapshot().Focused != tableInputID {
			t.Fatalf("Primary+%s lost tableInputID focus", sc.key)
		}
		// Primary+\ clears formatting
		if err := driver.SelectText(0, 5); err != nil {
			t.Fatal(err)
		}
		if err := driver.Chord(primaryModifier(), `\`); err != nil {
			t.Fatal(err)
		}
		if got := doc.Text(); got != initial {
			t.Fatalf("Primary+\\ clear after Primary+%s got %q, want %q", sc.key, got, initial)
		}
	}
}

func TestH47TableCellInlineRejectsBreakAtomicMathAndIME(t *testing.T) {
	// 1. Cross-<br> selection rejected without breaking table
	state, driver := testDriver(t)
	doc := state.session.Current()
	brSource := "| Col A | Col B |\n| --- | --- |\n| line1<br>line2 | tail |\n"
	doc.Replace(brSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, state.table.input.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if err := driver.Chord(primaryModifier(), "b"); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != brSource {
		t.Fatalf("cross-<br> bold mutated table:\n%s", doc.Text())
	}

	// 2. Cross-atomic inline math rejected without breaking table
	mathSource := "| Col A | Col B |\n| --- | --- |\n| pre $x^2$ post | tail |\n"
	doc.Replace(mathSource)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, state.table.input.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if err := driver.Chord(primaryModifier(), "b"); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != mathSource {
		t.Fatalf("cross-math bold mutated table:\n%s", doc.Text())
	}

	// 3. Active IME composition rejected without mutating source
	imeSource := "| Col A | Col B |\n| --- | --- |\n| hello world | tail |\n"
	doc.Replace(imeSource)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "zhongwen"}); err != nil {
		t.Fatal(err)
	}
	state.formatInline(cmdBold)
	if doc.Text() != imeSource {
		t.Fatalf("IME composing bold mutated table:\n%s", doc.Text())
	}
	if !state.table.tableComposing() {
		t.Fatal("expected IME composition to stay intact when format was refused")
	}
}
