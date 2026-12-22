package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	// "github.com/vivaui/viva/app" unused? Keep imports clean.
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/editing"
)

func TestMarkdownSourceAndSplitReplaceSingleStepUndoPreservesEncoding(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode gfx.ID
		want viewMode
	}{
		{"source", editModeID, editMode},
		{"split", splitModeID, splitMode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "# 标题\r\n\r\n旧词 alpha 旧词。\r\n\r\n> 另一行 旧词\r\n"
			original := append([]byte{0xef, 0xbb, 0xbf}, []byte(source)...)
			path := filepath.Join(t.TempDir(), "replace.md")
			if err := os.WriteFile(path, original, 0640); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			state.openFile(path)
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, tc.mode)
			if state.mode != tc.want {
				t.Fatalf("mode = %v, want %v", state.mode, tc.want)
			}
			clickID(t, driver, findDocumentID)
			if err := driver.Type("旧词"); err != nil {
				t.Fatal(err)
			}
			if len(state.find.matches) != 3 {
				t.Fatalf("matches = %v, want 3", state.find.matches)
			}
			if tc.want == editMode && state.sourceRect.Y < state.find.rect.Y+state.find.rect.Height {
				t.Fatalf("markdown find bar overlaps source: find=%+v source=%+v", state.find.rect, state.sourceRect)
			}
			clickID(t, driver, replaceInputID)
			if err := driver.Type("新词"); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, replaceOneID)
			wantOne := strings.Replace(source, "旧词", "新词", 1)
			if got := state.session.Current().Text(); got != wantOne {
				t.Fatalf("replace one = %q, want %q", got, wantOne)
			}
			if len(state.find.matches) != 2 {
				t.Fatalf("remaining matches after replace one = %d, want 2", len(state.find.matches))
			}
			clickID(t, driver, replaceAllID)
			wantAll := strings.ReplaceAll(source, "旧词", "新词")
			if got := state.session.Current().Text(); got != wantAll {
				t.Fatalf("replace all = %q, want %q", got, wantAll)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(wantAll)...)) {
				t.Fatalf("saved bytes lost BOM/CRLF: %q, err=%v", saved, err)
			}
			// Two Undo steps return cleanly to wantOne then source.
			if !state.session.Current().Editor.Undo() || state.session.Current().Text() != wantOne {
				t.Fatalf("first undo = %q, want %q", state.session.Current().Text(), wantOne)
			}
			if !state.session.Current().Editor.Undo() || state.session.Current().Text() != source {
				t.Fatalf("second undo = %q, want %q", state.session.Current().Text(), source)
			}
		})
	}
}

func TestMarkdownRenderedFindReplaceRegexCaseScopeAndFormats(t *testing.T) {
	source := "# Title\r\n\r\n**bold** item1 item2.\r\n\r\n| Col |\r\n| --- |\r\n| Cell1 |\r\n"
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte(source)...)
	path := filepath.Join(t.TempDir(), "rendered-replace.md")
	if err := os.WriteFile(path, original, 0640); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	// Verify regex + case-insensitive toggle works in rendered mode.
	if err := driver.Type(`item[0-9]`); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, findRegexID)
	clickID(t, driver, findCaseID)
	if state.mode != renderedMode || state.find.err != "" || len(state.find.matches) != 2 {
		t.Fatalf("rendered regex find = matches=%v error=%q mode=%v", state.find.matches, state.find.err, state.mode)
	}
	// Replace all regex matches in one Undo step.
	clickID(t, driver, replaceInputID)
	if err := driver.Type("tag"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceAllID)
	want := strings.Replace(strings.Replace(source, "item1", "tag", 1), "item2", "tag", 1)
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("rendered regex replace all = %q, want %q", got, want)
	}
	if !state.session.Current().Editor.Undo() || state.session.Current().Text() != source {
		t.Fatalf("rendered replace all did not undo cleanly: %q", state.session.Current().Text())
	}
	if !state.session.Current().Editor.Redo() || state.session.Current().Text() != want {
		t.Fatalf("rendered replace all did not redo cleanly: %q", state.session.Current().Text())
	}
	// Undo back to original for next check.
	state.session.Current().Editor.Undo()
	clickID(t, driver, findRegexID) // back to literal

	// Replace inside **bold** preserves markers, and table cell refuses pipe/newline.
	clickID(t, driver, findInputID)
	state.find.input.Editor.SetSelection(text.Range{Start: 0, End: state.find.input.Editor.RuneCount()})
	if err := driver.Type("bold"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceInputID)
	state.find.replaceInput.Editor.SetSelection(text.Range{Start: 0, End: state.find.replaceInput.Editor.RuneCount()})
	if err := driver.Type("strong"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceOneID)
	wantBold := strings.Replace(source, "**bold**", "**strong**", 1)
	if got := state.session.Current().Text(); got != wantBold {
		t.Fatalf("rendered inline bold replace = %q, want %q", got, wantBold)
	}

	// Table cell valid replace + pipe rejection.
	clickID(t, driver, findInputID)
	state.find.input.Editor.SetSelection(text.Range{Start: 0, End: state.find.input.Editor.RuneCount()})
	if err := driver.Type("Cell1"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceInputID)
	state.find.replaceInput.Editor.SetSelection(text.Range{Start: 0, End: state.find.replaceInput.Editor.RuneCount()})
	if err := driver.Type("Bad|Pipe"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceOneID)
	if state.session.Current().Text() != wantBold || !strings.Contains(state.message, "|") {
		t.Fatalf("table pipe replace was not rejected: src=%q msg=%q", state.session.Current().Text(), state.message)
	}
	clickID(t, driver, replaceInputID)
	state.find.replaceInput.Editor.SetSelection(text.Range{Start: 0, End: state.find.replaceInput.Editor.RuneCount()})
	if err := driver.Type("Cell2"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceOneID)
	wantTable := strings.Replace(wantBold, "Cell1", "Cell2", 1)
	if got := state.session.Current().Text(); got != wantTable {
		t.Fatalf("rendered table cell replace = %q, want %q", got, wantTable)
	}

	// Save & verify BOM + CRLF intact.
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(wantTable)...)) {
		t.Fatalf("rendered find/replace save altered BOM/CRLF: %q, err=%v", saved, err)
	}
}

func TestMarkdownRenderedReplaceHandlesMarkerCrossingAndCompositionGuard(t *testing.T) {
	source := "Text **bo**ld text\n"
	state, driver := compositionDriver(t, source)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	// Replace while IME composition is active must be rejected cleanly.
	openDocumentFind(state)
	state.find.input.Editor.Insert("bold")
	state.find.replaceInput.Editor.Insert("plain")
	syncDocumentFind(state)
	replaceDocumentMatches(state, false)
	if state.session.Current().Text() != source {
		t.Fatalf("composition guard failed during rendered replace: %q", state.session.Current().Text())
	}
	state.rich.input.CancelComposition()
	state.rich = renderedEditor{}
	syncDocumentFind(state)
	if len(state.find.matches) != 1 {
		t.Fatalf("marker-crossing match missing: %v", state.find.matches)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceOneID)
	want := "Text plain text\n"
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("marker-crossing rendered replace = %q, want %q", got, want)
	}
	// Verify source Tab indentation helper remains unaffected on Markdown vs CodeKind.
	if sourceIndentAvailable(state.mode, state.session.Current()) {
		t.Fatal("rendered markdown reported sourceIndentAvailable() == true")
	}
	// Selection-only scope works in renderedMode.
	state.session.Current().Replace("Alpha one\n\nAlpha two\n")
	state.find.open = false
	state.find.input.Editor = text.NewEditor("")
	state.find.replaceInput.Editor = text.NewEditor("")
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	state.selection = renderedSelection{
		active:          true,
		documentID:      state.session.Current().ID,
		source:          state.session.Current().Text(),
		sourceSelection: editing.TextSelection(0, len("Alpha one")),
	}
	state.rich = renderedEditor{}
	clickID(t, driver, findDocumentID)
	if !documentReplaceAvailable(state.mode, state.session.Current()) || state.find.scope.Start != 0 || state.find.scope.End != len("Alpha one") {
		t.Fatalf("rendered selection scope = %+v", state.find.scope)
	}
	if err := driver.Type("Alpha"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, findScopeID)
	clickID(t, driver, replaceInputID)
	if err := driver.Type("Beta"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceAllID)
	if got := state.session.Current().Text(); got != "Beta one\n\nAlpha two\n" {
		t.Fatalf("rendered selection-only replace = %q, want %q", got, "Beta one\n\nAlpha two\n")
	}
	_ = utf8.RuneCountInString("")
}
