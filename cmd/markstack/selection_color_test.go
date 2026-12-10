package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
)

func TestSelectionCrossBlockFormattingKeepsVisibleSelectionAndOneUndo(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	const source = "# 标题\r\n\r\n正文\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	a, b := strings.Index(source, "标题"), strings.Index(source, "正文")+len("正文")
	if !restoreRenderedTextSelection(state, editing.TextSelection(b, a)) {
		t.Fatal("could not restore backwards heading/paragraph selection")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.runFormat(cmdBold)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := "# **标题**\r\n\r\n**正文**\n"
	if current := state.session.Current(); current.Text() != want || !state.selection.active || state.selection.visible != "标题\n正文" || state.selection.sourceSelection.Anchor <= state.selection.sourceSelection.Head || driver.Snapshot().Focused != renderedSelectionID {
		t.Fatalf("cross-format source=%q selection=%+v focus=%v message=%q", current.Text(), state.selection, driver.Snapshot().Focused, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || !state.selection.active || state.selection.sourceSelection.Anchor <= state.selection.sourceSelection.Head {
		t.Fatal("one Undo lost the original source or backwards visible selection")
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != want || !state.selection.active {
		t.Fatal("Redo lost cross-block formatting or selection")
	}
}

func TestSelectionColorPopupCustomHexResetAndNativeUndo(t *testing.T) {
	for _, width := range []int{740, 960} {
		t.Run(strings.Repeat("w", width/100), func(t *testing.T) {
			keyboardAuditEnvironment(t)
			state, driver := testDriver(t)
			if err := driver.Resize(width, 500); err != nil {
				t.Fatal(err)
			}
			const source = `<span style="color:red;background-color:yellow">[**中文word**](https://example.com)</span>` + "\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.SetSelection(text.Range{End: state.rich.input.RuneCount()})
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			openForegroundColor(state)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			popup := state.chrome.selectionColor
			if !popup.open || driver.Snapshot().Focused != selectionColorInputID || popup.bounds.X < state.previewRect.X || popup.bounds.Y+popup.bounds.Height > state.previewRect.Y+state.previewRect.Height {
				t.Fatalf("color popup did not fit the native editor: %+v focus=%v", popup.bounds, driver.Snapshot().Focused)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("#09f"); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != source {
				t.Fatal("color input mutated Markdown before Apply")
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			got := state.session.Current().Text()
			if !strings.Contains(got, `color:#0099ff;background-color:#ca8a04`) || !strings.Contains(got, `[**`) || !strings.Contains(got, `](https://example.com)`) || state.chrome.selectionColor.open {
				t.Fatalf("custom color flattened nested styles: %q message=%q", got, state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != source {
				t.Fatal("color did not undo as one native transaction")
			}
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
				t.Fatal(err)
			}
			openBackgroundColor(state)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, selectionColorResetID)
			if got := state.session.Current().Text(); strings.Contains(got, "background-color:") || !strings.Contains(got, "color:#0099ff") {
				t.Fatalf("background reset changed foreground: %q", got)
			}
		})
	}
}

func TestSelectionColorPopupIMEAndEscapeProtectDocument(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	const source = "中文文字\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{End: state.rich.input.RuneCount()})
	openForegroundColor(state)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	popup := &state.chrome.selectionColor
	(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"}).Apply(popup.editor)
	applySelectionColor(state, "#f00", false)
	if !popup.open || state.session.Current().Text() != source {
		t.Fatal("color command persisted an IME preedit")
	}
	result, stop := onSelectionColorKey(state, gfx.KeyEvent{Target: selectionColorInputID, Key: gfx.KeyEscape})
	if !stop || result.Handled || !popup.open {
		t.Fatal("popup consumed native composition cancellation")
	}
	(app.TextEvent{Kind: app.TextCancelComposition}).Apply(popup.editor)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.selectionColor.open || state.session.Current().Text() != source || driver.Snapshot().Focused != richInputID {
		t.Fatal("Escape did not restore the original editor focus")
	}
	clickID(t, driver, editModeID)
	current := state.session.Current()
	current.Editor.SetSelection(text.Range{End: utf8.RuneCountInString(source) - 1})
	openForegroundColor(state)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	applySelectionColor(state, "#f00", false)
	if !strings.Contains(current.Text(), `color:#ff0000`) {
		t.Fatalf("source selection did not share the color command: %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if current.Text() != source {
		t.Fatal("source color did not undo atomically")
	}
}
