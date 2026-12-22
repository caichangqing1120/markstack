package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

func TestMECellMultilineLiteralHistory(t *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(t, "| A | B |\n| --- | --- |\n| old | keep |\n\nTail\n", false, 1200)
	clickID(t, driver, renderedTableCells.At(2))
	state.table.input.SetSelection(text.Range{End: 3})
	before := state.session.Current().Text()
	driver.SetClipboard("One\r\nTwo|三")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	d := state.session.Current()
	after := strings.Replace(before, "old", "One<br>Two\\|三", 1)
	if d.Text() != after || !state.table.active || state.table.input.String() != "One\nTwo|三" {
		t.Fatalf("literal paste: %q view=%q message=%q", d.Text(), state.table.input.String(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if d.Text() != after || !state.table.active {
		t.Fatalf("redo: %q", d.Text())
	}
	if err := driver.Type("续"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text(), "Two\\|三续") {
		t.Fatal(d.Text())
	}
	if _, err := state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertLineBreak}); err != nil {
		t.Fatal(err)
	}
	syncTableCell(state, d)
	if !strings.Contains(d.Text(), "三续<br>") {
		t.Fatal(d.Text())
	}
}

func TestMETableCardDeletionUsesNativeHistory(t *testing.T) {
	state, driver := testDriver(t)
	source := "Lead\n\n| A |\n| --- |\n| old |\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	result, ok := selectRenderedCard(state, 1)
	if !ok {
		t.Fatal("table is not selectable as a source card")
	}
	state.focusRequest, state.focusReset = result.Focus, true
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(state.session.Current().Text(), "| old |") {
		t.Fatalf("card not deleted: sel=%+v msg=%q focus=%v", state.selection, state.message, driver.Snapshot().Focused)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source {
		t.Fatal("native Undo lost table")
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(state.session.Current().Text(), "| old |") {
		t.Fatal("native Redo lost deletion")
	}
}

func TestMECrossCardNativeHistoryAcrossModes(t *testing.T) {
	state, driver := testDriver(t)
	source := "Lead\n\n| A |\n| --- |\n| cell |\n\n```go\nbody\n```\n\nTail\n"
	d := state.session.Current()
	d.Replace(source)
	clickID(t, driver, renderedModeID)
	stages := []string{source}
	clickID(t, driver, renderedTableCells.At(1))
	if err := driver.Type("|"); err != nil {
		t.Fatal(err)
	}
	stages = append(stages, d.Text())
	clickID(t, driver, renderedRows.At(2))
	if err := driver.Type("中文"); err != nil {
		t.Fatal(err)
	}
	stages = append(stages, d.Text())
	clickID(t, driver, renderedRows.At(3))
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	stages = append(stages, d.Text())
	for _, cycle := range []bool{true, false} {
		for n := 0; n < 3; n++ {
			want := stages[n+1]
			if cycle {
				if !d.Editor.Undo() {
					t.Fatal("native Undo empty")
				}
				want = stages[2-n]
			} else if !d.Editor.Redo() {
				t.Fatal("native Redo empty")
			}
			state.mode = []viewMode{editMode, splitMode, renderedMode}[n]
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			if d.Text() != want {
				t.Fatalf("native history across card/mode: got %q want %q", d.Text(), want)
			}
		}
	}
}

func TestMEParserCompatibilityBoundary(t *testing.T) {
	input := "---\ncaption: '[header](other.md)'\n---\n\n> [!NOTE]\n> [inside](other.md)\n"
	var links workspace.LinkIndex
	links.Update(input)
	blocks := markdownedit.Parse([]byte(input))
	inlines := markdownedit.ParseInlines([]byte(input))
	if len(links.Links) != 2 || links.At(15) != "other.md" || len(blocks) != 2 || blocks[0].Kind != markdownedit.FrontMatter || len(inlines) != 1 || inlines[0].Span.Start != 51 {
		t.Fatalf("compatibility boundary changed: links=%+v blocks=%+v inlines=%+v", links.Links, blocks, inlines)
	}
}

func TestMERejectedCodeDraftKeepsRedoAndCanDiscard(t *testing.T) {
	state, driver := testDriver(t)
	d := state.session.Current()
	const initial = "```go\nbody\n```\n\nTail\n"
	d.Replace(initial)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("\n```\nnext"); err != nil {
		t.Fatal(err)
	}
	if d.Text() != initial || !d.Editor.CanRedo() || !state.hasCardDraft() || state.codeBlock.input.String() != "body\n```\nnext" {
		t.Fatal("candidate changed source/history or lost literal input")
	}
	if state.flushCardDraft() {
		t.Fatal("invalid draft silently abandoned")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.hasCardDraft() || d.Text() != initial || !d.Editor.CanRedo() {
		t.Fatal("Escape failed to discard only the pending draft")
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if d.Text() != strings.Replace(initial, "body", "bodyX", 1) {
		t.Fatal("rejected draft destroyed native Redo")
	}
}

func TestMEInvalidCellDraftKeepsLiteralInput(t *testing.T) {
	state, driver := testDriver(t)
	d := state.session.Current()
	const initial = "| A |\n| --- |\n| old |\n\nTail\n"
	d.Replace(initial)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(1))
	beforeUndo, beforeRedo := d.Editor.CanUndo(), d.Editor.CanRedo()
	driver.SetClipboard("a\x00b")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if d.Text() != initial || !state.hasCardDraft() || state.table.input.String() != "olda\x00b" || strings.Contains(state.message, "源码") {
		t.Fatalf("invalid cell lost literal input or changed source: %q view=%q message=%q", d.Text(), state.table.input.String(), state.message)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.hasCardDraft() || d.Text() != initial || d.Editor.CanUndo() != beforeUndo || d.Editor.CanRedo() != beforeRedo {
		t.Fatal("discarded candidate changed source history")
	}
}

func TestMECellMultilineGeometryAndPreview(t *testing.T) {
	state, driver := testDriver(t)
	d := state.session.Current()
	d.Replace("| A |\n| --- |\n| old |\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(1))
	state.table.input.SetSelection(text.Range{End: state.table.input.RuneCount()})
	driver.SetClipboard("One\n\nTwo|")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	state.table.input.MoveTo(0, false)
	first, _ := state.table.CaretBounds()
	state.table.input.MoveTo(state.table.input.RuneCount(), false)
	last, ok := state.table.CaretBounds()
	if !ok || last.Y <= first.Y+state.table.textStyle.Size {
		t.Fatalf("multiline caret has no row geometry: first=%+v last=%+v", first, last)
	}
	pos, ok := state.table.OffsetAt(gfx.Point{X: last.X, Y: last.Y + last.Height/2})
	if !ok || pos != len("One\n\nTwo|") {
		t.Fatalf("multiline pointer=%d", pos)
	}
	clickID(t, driver, renderedRows.At(1))
	var one, two bool
	for _, label := range driver.Snapshot().Texts {
		if strings.Contains(label.Value, "<br>") {
			t.Fatalf("raw break rendered: %q", label.Value)
		}
		one = one || label.Value == "One"
		two = two || label.Value == "Two|"
	}
	if !one || !two {
		t.Fatal("multiline preview lost literal lines")
	}
}

func TestMERejectedDraftSurvivesHistoryAndCardActions(t *testing.T) {
	for _, kind := range []string{"code", "table"} {
		t.Run(kind, func(t *testing.T) {
			state, driver := testDriver(t)
			d := state.session.Current()
			input := "```go\nbody\n```\n\nTail\n"
			bad := "\n```\nnext"
			if kind == "table" {
				input = "| A |\n| --- |\n| old |\n\nTail\n"
				bad = "a\x00b"
			}
			d.Replace(input)
			clickID(t, driver, renderedModeID)
			if kind == "code" {
				clickID(t, driver, renderedRows.At(0))
			} else {
				clickID(t, driver, renderedTableCells.At(1))
			}
			if err := driver.Type("X"); err != nil {
				t.Fatal(err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			driver.SetClipboard(bad)
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			for _, key := range []rune{'z', 'y'} {
				if _, err := driver.ShortcutChord(primaryModifier(), key); err != nil {
					t.Fatal(err)
				}
				if !state.hasCardDraft() || d.Text() != input || !d.Editor.CanRedo() {
					t.Fatalf("%c discarded candidate", key)
				}
			}
			if kind == "code" {
				state.deleteCodeBlock(false)
				state.exitCodeBlockToParagraph()
			} else {
				applyTableAction(state, markdownedit.RowBelow, true)
			}
			selectRenderedCard(state, 0)
			if !state.hasCardDraft() || d.Text() != input {
				t.Fatal("card action discarded candidate")
			}
		})
	}
}

func TestMECodeBackwardNativeReplacementHistory(t *testing.T) {
	state, driver := testDriver(t)
	d := state.session.Current()
	const input = "```go\nabcd\n```\n\nTail\n"
	d.Replace(input)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.codeBlock.input.SetSelection(text.Range{Start: 3, End: 1})
	_, err := state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "中", HasReplacement: true, Replacement: app.TextRange{Start: 1, End: 3}})
	if err != nil {
		t.Fatal(err)
	}
	state.syncCodeBlockEdit(d, nil)
	if d.Text() != strings.Replace(input, "abcd", "a中d", 1) {
		t.Fatal("native replacement changed neighboring bytes")
	}
	state.stepCodeBlockHistory(app.TextUndo)
	if d.Text() != input || state.codeBlock.input.Caret() != 1 || state.codeBlock.input.Selection() != (text.Range{Start: 1, End: 3}) {
		t.Fatal("native Undo lost backward selection")
	}
}

func TestMEEncodedCellSourceCoordinates(t *testing.T) {
	state, driver := testDriver(t)
	d := state.session.Current()
	const input = "| A |\n| --- |\n| a\\|b |\n\nTail\n"
	d.Replace(input)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(1))
	state.table.input.MoveTo(2, false)
	at := strings.Index(input, "a\\|b") + len("a\\|")
	if got := state.formatContext().caret; got != at {
		t.Fatalf("format source caret=%d want=%d", got, at)
	}
	line, column := state.statusCaret(tableInputID)
	wantLine, wantColumn := state.stats.CaretLocation(at)
	if line != wantLine || column != wantColumn {
		t.Fatalf("status source position %d:%d want %d:%d", line, column, wantLine, wantColumn)
	}
	if !state.focusMarkdownSource(at, at, true) || !state.table.active || state.table.input.Caret() != 2 {
		t.Fatal("source location did not restore decoded caret")
	}
}
