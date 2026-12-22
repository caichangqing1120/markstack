package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/editing"
	"markstack/internal/richedit"
)

func mdHTMLFixture(t *testing.T, source string) (*model, *app.Driver) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "md.mh")
	if e := os.WriteFile(path, []byte(source), 0600); e != nil {
		t.Fatal(e)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if e := driver.Resize(1100, 700); e != nil {
		t.Fatal(e)
	}
	return state, driver
}
func mdHTMLText(t *testing.T, state *model, event app.TextEvent) {
	t.Helper()
	if _, e := state.onHTMLTextEvent(event); e != nil {
		t.Fatal(e)
	}
}
func TestMDWholeBlockStylesSelectionEnterAndHistory(t *testing.T) {
	source := "\ufeff<p data-x=' keep '>A&amp;<b title='bold'>中B</b><i>C</i>D</p>\r\n<!-- keep -->\r\n<custom x='&amp;'>opaque</custom>"
	state, driver := mdHTMLFixture(t, source)
	clickID(t, driver, htmlLeafRows.At(1))
	if state.html.input.String() != "A&中BCD" {
		t.Fatalf("not whole visible block: %q", state.html.input.String())
	}
	state.html.input.SetSelection(text.Range{Start: 5, End: 1})
	mdHTMLText(t, state, app.TextEvent{Kind: app.TextInsert, Text: "<&"})
	want := `<p data-x=' keep '>A&lt;&amp;D</p>` + "\r\n<!-- keep -->\r\n<custom x='&amp;'>opaque</custom>"
	if state.session.Current().Text() != want {
		t.Fatalf("cross leaf edit=%q", state.session.Current().Text())
	}
	mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	if state.html.input.Selection() != (text.Range{Start: 1, End: 5}) || state.html.input.Caret() != 1 {
		t.Fatal("oriented block selection lost")
	}
	state.insertHTMLParagraph()
	split := state.session.Current().Text()
	if !strings.Contains(split, "<p data-x=' keep '>A</p>\r\n<p>D</p>") {
		t.Fatal(split)
	}
	mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	if state.session.Current().Text() != strings.TrimPrefix(source, "\ufeff") {
		t.Fatal("Enter was not atomic")
	}
	mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextRedo})
	if state.session.Current().Text() != split {
		t.Fatal("Enter redo failed")
	}
	if e := state.session.Save(state.session.Active, ""); e != nil {
		t.Fatal(e)
	}
	saved, e := os.ReadFile(state.session.Current().Path)
	if e != nil || !bytes.Equal(saved, []byte("\ufeff"+split)) {
		t.Fatal("BOM/CRLF lost")
	}
}
func TestMDHTMLInlineToolbarAndLinkEditor(t *testing.T) {
	source := `<p data-x='keep'>ab<b title='keep'>cd</b>ef</p><!--keep-->`
	state, driver := mdHTMLFixture(t, source)
	clickID(t, driver, htmlLeafRows.At(0))
	state.html.input.SetSelection(text.Range{Start: 1, End: 5})
	state.runFormat(cmdItalic)
	for _, l := range richedit.Parse([]byte(state.session.Current().Text())).Blocks[0].Leaves {
		if strings.ContainsAny(l.Visible, "bcde") && !l.Italic {
			t.Fatal("cross-style italic not applied")
		}
	}
	if state.html.input.String() != "abcdef" {
		t.Fatal("markup leaked into input")
	}
	state.runFormat(cmdLink)
	if !state.chrome.linkOpen || state.focusRequest != linkInputID {
		t.Fatal("HTML link editor missing")
	}
	state.chrome.linkInput.Editor = text.NewEditor("https://example.test/?x=1&y=2")
	state.applyLinkBlock()
	if state.chrome.linkOpen || !strings.Contains(state.session.Current().Text(), "https://example.test/?x=1&amp;y=2") {
		t.Fatalf("link=%q message=%q", state.session.Current().Text(), state.message)
	}
	for range 2 {
		mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	}
	if state.session.Current().Text() != source {
		t.Fatal("format/link undo did not restore attributes")
	}
}
func TestMDUnknownCardGapCutAndUndo(t *testing.T) {
	source := "<p>before</p>\r\n<custom x='  &amp; '><!-- raw -->\r\nopaque</custom>\r\n<p>after</p>"
	for _, kind := range []editing.GapKind{editing.GapBeforeBlock, editing.GapAfterBlock} {
		t.Run(string(rune('0'+kind)), func(t *testing.T) {
			state, driver := mdHTMLFixture(t, source)
			b := state.html.parsed.Blocks[1]
			clickID(t, driver, htmlBlocks.At(1))
			if state.mode != renderedMode || state.sourceLocation != nil || state.html.selection.Card != b.Start {
				t.Fatal("single click did not select card")
			}
			state.html.htmlAtomicGap(kind)
			mdHTMLText(t, state, app.TextEvent{Kind: app.TextInsert, Text: "新<&"})
			if !strings.Contains(state.session.Current().Text(), "<p>新&lt;&amp;</p>") || !strings.Contains(state.session.Current().Text(), source[b.Start:b.End]) {
				t.Fatal("gap insertion rewrote unknown HTML")
			}
			mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
			if state.session.Current().Text() != source {
				t.Fatal("gap undo failed")
			}
			state.html.selectHTMLBlock(1)
			result := state.onShortcut(gfx.KeyEvent{Target: htmlInputID, Text: "x", Modifiers: primaryModifier()})
			if !result.Handled || result.ClipboardText != source[b.Start:b.End] || strings.Contains(state.session.Current().Text(), "<custom") {
				t.Fatalf("card cut failed result=%+v source=%q message=%q sel=%+v", result, state.session.Current().Text(), state.message, state.html.selection)
			}
			state.runFormat(cmdUndo)
			if state.session.Current().Text() != source || state.html.selection.Card != b.Start {
				t.Fatal("card undo failed")
			}
		})
	}
}
func TestMDCrossStyledBlocksCutEnterAndTableTab(t *testing.T) {
	source := `<p>a<b>bc</b></p>` + "\r\n" + `<h2>middle</h2>` + "\r\n" + `<p><i>de</i>f</p><!--keep-->`
	state, driver := mdHTMLFixture(t, source)
	clickID(t, driver, htmlLeafRows.At(0))
	state.html.crossSelection = &htmlCrossSelection{blockIndex: 0, lastBlock: 2, start: 2, end: 1, source: source, documentID: state.session.Current().ID}
	state.html.fillCrossVisible()
	state.insertHTMLParagraph()
	if got := state.session.Current().Text(); got != `<p>a<b>b</b></p>`+"\r\n"+`<p><i>e</i>f</p><!--keep-->` {
		t.Fatalf("cross Enter=%q message=%q", got, state.message)
	}
	mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	if state.session.Current().Text() != source || state.html.crossSelection == nil {
		t.Fatal("cross selection history lost")
	}
	table := `<table><tr><td><b>A&amp;</b></td><td>B</td></tr></table><!--keep-->`
	state, driver = mdHTMLFixture(t, table)
	clickID(t, driver, htmlLeafRows.At(1))
	state.navigateHTMLTable(false)
	if len(state.html.parsed.Blocks) != 4 || state.html.blockIndex != 2 {
		t.Fatal("Tab did not append row")
	}
	mdHTMLText(t, state, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	if state.session.Current().Text() != table {
		t.Fatal("table row undo failed")
	}
}
func TestMDActiveStyleRunsAndVisualHomeEnd(t *testing.T) {
	state, driver := mdHTMLFixture(t, `<p>ab<b>cd</b><i>ef</i>gh</p>`)
	clickID(t, driver, htmlLeafRows.At(0))
	if len(state.html.segments) < 4 {
		t.Fatal("missing style runs")
	}
	state.html.input.MoveTo(3, false)
	if !state.html.moveKey(gfx.KeyEvent{Key: gfx.KeyHome}) || state.html.input.Caret() != 0 {
		t.Fatal("Home stopped at an inline style boundary")
	}
	state.html.input.MoveTo(3, false)
	if !state.html.moveKey(gfx.KeyEvent{Key: gfx.KeyEnd}) || state.html.input.Caret() != 8 {
		t.Fatal("End stopped at an inline style boundary")
	}
	// Native source positions stay independent of the font of each run.
	for _, s := range state.html.segments {
		if s.start > s.end || s.end > len(state.html.input.String()) || !utf8.ValidString(state.html.input.String()[:s.start]) {
			t.Fatal("invalid style coordinates")
		}
	}
}
