package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestPlainPasteLiteralCodecDoesNotCreateAnyInlineOrHTMLObject(t *testing.T) {
	for _, value := range []string{"**bold**", "==highlight==", "$x$", "x^2^", ":smile:", "<table>", "a\tb", "[label](p.md)", `&#40; \ [x]`, `\(text\) &#91;`} {
		encoded := markdownedit.LiteralMarkdown(value)
		if got := markdownedit.VisibleLiteralMarkdown(encoded); got != value {
			t.Errorf("literal codec round trip=%q want=%q", got, value)
		}
		projection := markdownedit.ParseProjection([]byte(encoded + "\n"))
		blocks := markdownedit.Parse([]byte(encoded + "\n"))
		if len(blocks) != 1 || !blocks[0].Editable || blocks[0].Visible != value {
			t.Errorf("literal value is not editable: encoded=%q blocks=%+v", encoded, blocks)
		}
		var document markdown.Document
		markdownview.Parse(&document, encoded+"\n", true)
		if len(projection.Technical) > 0 || len(document.Blocks) != 1 || markdownview.Plain(&document, 0) != value {
			t.Errorf("plain value=%q became syntax: encoded=%q technical=%+v", value, encoded, projection.Technical)
		}
	}
}

func TestPlainPasteNativeBodyBypassesHTMLAndSmartSyntaxWithOneUndo(t *testing.T) {
	for _, value := range []string{"**bold**", "<table>", "a\tb", "[label](p.md)"} {
		t.Run(value, func(t *testing.T) {
			state, driver, filename, original := renderedSourceCollisionFixture(t, "Alpha beta\n\nTail\n", false, 740)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			previous := readNativeClipboardHTML
			t.Cleanup(func() { readNativeClipboardHTML = previous })
			reads := 0
			readNativeClipboardHTML = func() string { reads++; return "<h1>Wrong clipboard type</h1>" }
			driver.SetClipboard(value)
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'v'); err != nil {
				t.Fatal(err)
			}
			if reads != 0 || !state.rich.active || state.rich.input.String() != "Alpha "+value || state.mode != renderedMode {
				t.Fatalf("plain paste used smart paste: source=%q editor=%q HTML reads=%d message=%q", state.session.Current().Text(), state.rich.input.String(), reads, state.message)
			}
			want := "Alpha " + markdownedit.LiteralMarkdown(value) + "\r\n\r\nTail\r\n"
			if state.session.Current().Text() != want {
				t.Fatalf("literal source=%q want=%q", state.session.Current().Text(), want)
			}
			expectRenderedCollisionSave(t, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
			if err := driver.Type("续"); err != nil {
				t.Fatal(err)
			}
			if state.rich.input.String() != "Alpha "+value+"续" {
				t.Fatalf("typing after plain paste=%q message=%q", state.rich.input.String(), state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != want {
				t.Fatalf("typing Undo rewrote encoded paste: %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			expectRenderedCollisionSave(t, state, driver, filename, original)
			if state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) {
				t.Fatalf("Undo selection=%+v", state.rich.input.Selection())
			}
		})
	}
}

func TestPlainPasteInsideExistingFormatPreservesSurroundingSource(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha **beta** tail\n\nUnknown <x-raw>keep</x-raw>\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	pastePlainText(state, "[x](p.md)")
	if !state.rich.active || state.rich.input.String() != "Alpha [x](p.md) tail" || !strings.HasPrefix(state.session.Current().Text(), "Alpha **") || !strings.HasSuffix(state.session.Current().Text(), "** tail\n\nUnknown <x-raw>keep</x-raw>\n") {
		t.Fatalf("formatted plain paste=%q active=%v message=%q", state.session.Current().Text(), state.rich.active, state.message)
	}
	state.stepSourceHistory(app.TextUndo, false)
	if state.session.Current().Text() != source {
		t.Fatal("formatted paste was not one Undo")
	}
}

func TestPlainPasteMultilineTSVAndListBodiesKeepNativeEditing(t *testing.T) {
	for _, tc := range []struct{ name, source, value string }{
		{"multiline TSV", "Alpha beta\n\nTail\n", "**a**\tb\n[x](p.md)\t<table>"},
		{"task body", "- [ ] Alpha beta\n\nTail\n", "**literal**"},
		{"list body", "- Alpha beta\n\nTail\n", "**literal**"},
		{"quote body", "> Alpha beta\n\nTail\n", "**literal**"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(tc.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			pastePlainText(state, tc.value)
			if !state.rich.active || state.rich.input.String() != "Alpha "+tc.value || strings.Contains(state.session.Current().Text(), "| --- |") {
				t.Fatalf("%s plain text became structure or lost editor: source=%q input=%q message=%q", tc.name, state.session.Current().Text(), state.rich.input.String(), state.message)
			}
			state.stepSourceHistory(app.TextUndo, false)
			if state.session.Current().Text() != tc.source {
				t.Fatal("plain paste was not one Undo")
			}
		})
	}
}

func TestPlainPasteTableDelimitersAndEmojiShortcodesRemainLiteralText(t *testing.T) {
	for _, value := range []string{"(plain)", "[label](p.md)", ":smile:"} {
		state, driver := testDriver(t)
		const source = "| A |\n| --- |\n| old |\n\nTail\n"
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedTableCells.At(1))
		if err := driver.SelectText(0, 3); err != nil {
			t.Fatal(err)
		}
		pastePlainText(state, value)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !state.table.active || !state.table.cell.Editable || state.table.input.String() != value {
			t.Fatalf("literal cell paste %q became object/uneditable: source=%q cell=%+v", value, state.session.Current().Text(), state.table.cell)
		}
		if err := driver.SelectText(0, len([]rune(value))); err != nil {
			t.Fatal(err)
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil || driver.Clipboard() != value {
			t.Fatalf("literal copy=%q err=%v", driver.Clipboard(), err)
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != source {
			t.Fatal("literal cell paste was not one Undo")
		}
	}
}

func TestPlainPasteSpecialSourceAndRevealSurfacesStayLiteral(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		mode               viewMode
		target             gfx.ID
		start, end         int
		reveal             bool
	}{
		{"code", "```go\nalpha beta\n```\n\nTail\n", "```go\nalpha **x**\n```\n\nTail\n", renderedMode, renderedRows.At(0), 6, 10, false},
		{"cell", "| A |\n| --- |\n| alpha beta |\n\nTail\n", "| A |\n| --- |\n| alpha \\*\\*x\\*\\* |\n\nTail\n", renderedMode, renderedTableCells.At(1), 6, 10, false},
		{"source", "alpha beta\n\nTail\n", "alpha **x**\n\nTail\n", editMode, sourceID, 6, 10, false},
		{"split source", "alpha beta\n\nTail\n", "alpha **x**\n\nTail\n", splitMode, sourceID, 6, 10, false},
		{"reveal", "# alpha beta\n\nTail\n", "# alpha **x**\n\nTail\n", renderedMode, renderedRows.At(0), 8, 12, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(tc.source)
			state.cmdReg().setViewMode(tc.mode)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, tc.target)
			if tc.reveal {
				state.rich.input.MoveTo(0, false)
				state.refreshInlineReveal()
				if state.rich.revealState.active == nil {
					t.Fatal("reveal did not open")
				}
			}
			if err := driver.SelectText(tc.start, tc.end); err != nil {
				t.Fatal(err)
			}
			driver.SetClipboard("**x**")
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'v'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != tc.want {
				t.Fatalf("plain paste=%q want=%q message=%q", got, tc.want, state.message)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != tc.source {
				t.Fatalf("one Undo=%q", state.session.Current().Text())
			}
		})
	}
}

func TestPlainPasteCrossBlockAndWholeCardUseOneSourceTransaction(t *testing.T) {
	for _, wholeCard := range []bool{false, true} {
		state, driver := testDriver(t)
		source := "First\n\nSecond\n\nTail\n"
		if wholeCard {
			source = "```mermaid\ngraph TD\nA-->B\n```\n\nTail\n"
		}
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		if wholeCard {
			if _, ok := selectRenderedCard(state, 0); !ok {
				t.Fatal("card not selected")
			}
		} else {
			clickID(t, driver, renderedRows.At(0))
			if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
		}
		if !state.selection.active {
			t.Fatal("no cross-block/card selection")
		}
		result := pastePlainText(state, "**plain**")
		if !result.Handled || !strings.Contains(state.session.Current().Text(), `\*\*plain\*\*`) || strings.Contains(state.session.Current().Text(), "mermaid") || !strings.HasSuffix(state.session.Current().Text(), "Tail\n") {
			t.Fatalf("card=%v paste=%q message=%q", wholeCard, state.session.Current().Text(), state.message)
		}
		state.stepSourceHistory(app.TextUndo, false)
		if state.session.Current().Text() != source {
			t.Fatalf("card=%v Undo=%q selection=%+v", wholeCard, state.session.Current().Text(), state.selection)
		}
	}
}

func TestPlainPasteCrossCellDoesNotInterpretTSVAndIMEReadModeReject(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| abc | def |\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	a, _ := state.preview.blocks[0].table.cells[2].view.CaretAt(1)
	b, _ := state.preview.blocks[0].table.cells[3].view.CaretAt(2)
	if err := driver.Press(a.X, a.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(b.X, b.Y+3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(b.X, b.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.selection.tableText == nil {
		t.Fatal("cross-cell selection missing")
	}
	state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"})
	pastePlainText(state, "wrong")
	if state.session.Current().Text() != source {
		t.Fatal("paste committed preedit")
	}
	state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	pastePlainText(state, "**x**\ty")
	if got := state.session.Current().Text(); got != "| A | B |\n| --- | --- |\n| a\\*\\*x\\*\\*&#9;y | f |\n\nTail\n" {
		t.Fatalf("cross-cell plain paste=%q message=%q", got, state.message)
	}
	state.stepSourceHistory(app.TextUndo, false)
	if state.session.Current().Text() != source {
		t.Fatal("cross-cell paste was not one Undo")
	}
	state.cmdReg().setViewMode(readMode)
	pastePlainText(state, "wrong")
	if canPasteClipboardPlain(state) || state.session.Current().Text() != source {
		t.Fatal("read mode accepted paste")
	}
}

func TestPlainPasteRightClickEntryAndLegacyHTMLPreserveUnknownBytes(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	driver.SetClipboard("<table>")
	clickID(t, driver, renderedContextItems.At(renderedContextPastePlain))
	if got := state.session.Current().Text(); got != "Alpha \\<table\\>\n" {
		t.Fatalf("right-click plain paste=%q", got)
	}
	filename := filepath.Join(t.TempDir(), "legacy.mh")
	const legacy = `<p>Alpha beta</p><!--keep--><unknown>opaque</unknown>`
	if err := os.WriteFile(filename, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(filename) {
		t.Fatal(state.message)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, htmlLeafRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	pastePlainText(state, "<table> **x**")
	want := `<p>Alpha &lt;table&gt; **x**</p><!--keep--><unknown>opaque</unknown>`
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("legacy plain paste=%q", got)
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filename); err != nil || !bytes.Equal(data, []byte(want)) {
		t.Fatalf("legacy bytes=%q err=%v", data, err)
	}
}

func TestPlainPasteSourceRightClickIsAvailableWithoutAIOrSpelling(t *testing.T) {
	for _, extension := range []string{"md", "go", "txt", "mh"} {
		t.Run(extension, func(t *testing.T) {
			state, driver := testDriver(t)
			state.preferences.DisableSpellCheck = true
			filename := filepath.Join(t.TempDir(), "source."+extension)
			if err := os.WriteFile(filename, []byte("Alpha beta\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if !state.openFile(filename) {
				t.Fatal(state.message)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, editModeID)
			clickID(t, driver, sourceID)
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			caret, ok := state.source.CaretBounds()
			if !ok {
				t.Fatal("source has no selected caret")
			}
			if err := driver.ClickButton(caret.X-2, caret.Y+caret.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if !state.renderedContext.open {
				t.Fatal("source right click has no plain-paste command")
			}
			driver.SetClipboard("**plain**")
			clickID(t, driver, renderedContextItems.At(renderedContextPastePlain))
			if got := state.session.Current().Text(); got != "Alpha **plain**\n" {
				t.Fatalf("source context plain paste=%q", got)
			}
		})
	}
}
