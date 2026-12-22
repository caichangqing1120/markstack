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

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/chromestate"
)

func TestFindScopeTracksCommittedEditsAndNeverFallsBackAfterBoundaryCross(t *testing.T) {
	state, driver := testDriver(t)
	const original = "prefix target one target suffix target\n"
	current := state.session.Current()
	current.Replace(original)
	clickID(t, driver, editModeID)
	a, b := strings.Index(original, "target"), strings.Index(original, " suffix")
	current.Editor.SetSelection(text.Range{Start: a, End: b})
	openDocumentFind(state)
	state.find.input.Editor.Insert("target")
	state.find.selectedOnly = true
	syncDocumentFind(state)
	if len(state.find.matches) != 2 {
		t.Fatalf("initial scope found %v", state.find.matches)
	}
	if err := current.EditRange(0, 0, "中文 "); err != nil {
		t.Fatal(err)
	}
	syncDocumentFind(state)
	if state.find.scope.Start != a+len("中文 ") || state.find.scope.End != b+len("中文 ") || len(state.find.matches) != 2 {
		t.Fatalf("prefix edit did not move scope: scope=%+v matches=%v", state.find.scope, state.find.matches)
	}
	start := state.find.scope.Start
	if err := current.EditRange(start-1, start+2, "X"); err != nil {
		t.Fatal(err)
	}
	syncDocumentFind(state)
	before := current.Text()
	state.find.replaceInput.Editor.Insert("REPLACED")
	replaceDocumentMatches(state, true)
	if state.find.err == "" || len(state.find.matches) != 0 || !state.find.selectedOnly || current.Text() != before {
		t.Fatalf("crossed scope silently broadened: scope=%+v err=%q matches=%v source=%q", state.find.scope, state.find.err, state.find.matches, current.Text())
	}
}

func TestFindScopeIgnoresCancelledSourceIMEAcrossBoundary(t *testing.T) {
	state, driver := testDriver(t)
	const source = "prefix target one suffix\n"
	current := state.session.Current()
	current.Replace(source)
	clickID(t, driver, editModeID)
	a, b := strings.Index(source, "target"), strings.Index(source, " suffix")
	current.Editor.SetSelection(text.Range{Start: a, End: b})
	openDocumentFind(state)
	state.find.input.Editor.Insert("target")
	state.find.selectedOnly = true
	syncDocumentFind(state)
	current.Editor.SetSelection(text.Range{Start: a - 1, End: a + 3})
	(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"}).Apply(editoradapter.Native(current.Editor))
	syncDocumentFind(state)
	if !state.find.engine.ScopeValid || state.find.scope != (text.Span{Start: a, End: b}) {
		t.Fatalf("preedit invalidated committed scope: %+v valid=%v", state.find.scope, state.find.engine.ScopeValid)
	}
	(app.TextEvent{Kind: app.TextCancelComposition}).Apply(editoradapter.Native(current.Editor))
	syncDocumentFind(state)
	if !state.find.engine.ScopeValid || len(state.find.matches) != 1 || current.Text() != source {
		t.Fatal("cancelled preedit changed search scope or source")
	}
	current.Editor.SetSelection(text.Range{Start: a - 1, End: a + 3})
	(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"}).Apply(editoradapter.Native(current.Editor))
	(app.TextEvent{Kind: app.TextInsert, Text: "新"}).Apply(editoradapter.Native(current.Editor))
	syncDocumentFind(state)
	if state.find.engine.ScopeValid || state.find.err == "" || !state.find.selectedOnly {
		t.Fatal("committed cross-boundary IME edit did not invalidate scope")
	}
}

func TestFindQueryAndReplacementPreeditNeverNavigateOrWriteDocument(t *testing.T) {
	for _, field := range []string{"query", "replacement"} {
		for _, action := range []string{"navigate", "replace", "close", "Enter"} {
			t.Run(field+"/"+action, func(t *testing.T) {
				state, driver := testDriver(t)
				const source = "one one\n"
				state.session.Current().Replace(source)
				clickID(t, driver, editModeID)
				openDocumentFind(state)
				state.find.input.Editor.Insert("one")
				state.find.replaceInput.Editor.Insert("new")
				syncDocumentFind(state)
				input, owner := state.find.input.Editor, findInputID
				if field == "replacement" {
					input, owner = state.find.replaceInput.Editor, replaceInputID
				}
				input.SetSelection(text.Range{Start: 0, End: input.RuneCount()})
				(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"}).Apply(input)
				switch action {
				case "navigate":
					state.find.step(1)
				case "replace":
					replaceDocumentMatches(state, true)
				case "close":
					if focus := closeDocumentFind(state); focus != owner {
						t.Errorf("close moved IME focus=%v want=%v", focus, owner)
					}
				case "Enter":
					if result := state.onKey(gfx.KeyEvent{Target: owner, Key: gfx.KeyEnter}); result.Handled {
						t.Error("search consumed the IME confirmation Enter")
					}
				}
				if !state.find.open || state.find.index != 0 || state.session.Current().Text() != source {
					t.Fatalf("find acted on preedit: open=%v index=%d source=%q", state.find.open, state.find.index, state.session.Current().Text())
				}
				if _, composing := input.Composition(); !composing {
					t.Fatal("find action discarded preedit")
				}
			})
		}
	}
}

func TestFindScopeReadSelectionAndVisibleMatchNeverOpensRawDrawer(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Target target targets\n\nOutside target\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	state.reading.Source, state.reading.DocumentID = source, state.session.Current().ID
	state.reading.Selection.Select(chromestate.TextPoint{Surface: 0, Offset: 0}, chromestate.TextPoint{Surface: 0, Offset: 13})
	openDocumentFind(state)
	state.find.input.Editor.Insert("target")
	state.find.selectedOnly = true
	state.find.engine.WholeWord = true
	state.find.caseSensitive = false
	syncDocumentFind(state)
	if !state.find.engine.ScopeValid || state.find.scope != (text.Span{Start: 0, End: 13}) || len(state.find.matches) != 2 || state.sourceLocation != nil {
		t.Fatalf("read scope=%+v valid=%v matches=%v raw=%v err=%q", state.find.scope, state.find.engine.ScopeValid, state.find.matches, state.sourceLocation, state.find.err)
	}
}

func TestWholeWordFindFlagsAlsoApplyToLegacyHTMLAndRawSource(t *testing.T) {
	for _, sourceMode := range []bool{false, true} {
		state, driver := testDriver(t)
		filename := filepath.Join(t.TempDir(), "legacy.mh")
		if err := os.WriteFile(filename, []byte(`<p>Target target targets</p>`), 0600); err != nil {
			t.Fatal(err)
		}
		if !state.openFile(filename) {
			t.Fatal(state.message)
		}
		if sourceMode {
			state.cmdReg().setViewMode(editMode)
		}
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		openDocumentFind(state)
		state.find.input.Editor.Insert("t.rget")
		state.find.regex, state.find.engine.WholeWord = true, true
		state.find.caseSensitive = false
		syncDocumentFind(state)
		if len(state.find.matches) != 2 {
			t.Fatalf("sourceMode=%v insensitive regex whole-word=%v err=%q", sourceMode, state.find.matches, state.find.err)
		}
		state.find.caseSensitive = true
		syncDocumentFind(state)
		if len(state.find.matches) != 1 {
			t.Fatalf("sourceMode=%v case flag ignored=%v", sourceMode, state.find.matches)
		}
	}
}

func TestRenderedFindSingleRegexReplacementExpandsCaptureGroups(t *testing.T) {
	state, driver := testDriver(t)
	const source = "item12 item34\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	openDocumentFind(state)
	state.find.input.Editor.Insert(`item(\d+)`)
	state.find.regex = true
	state.find.replaceInput.Editor.Insert("value${1}")
	replaceDocumentMatches(state, false)
	if got := state.session.Current().Text(); got != "value12 item34\n" {
		t.Fatalf("capture replacement=%q message=%q", got, state.message)
	}
}

func TestReconcileFindScopeBoundaryAndInnerEdits(t *testing.T) {
	const source = "pre abc post"
	for _, tc := range []struct {
		after string
		want  text.Span
		valid bool
	}{
		{"pre 中文abc post", text.Span{Start: 10, End: 13}, true},
		{"pre abc中文 post", text.Span{Start: 4, End: 7}, true},
		{"pre a中文bc post", text.Span{Start: 4, End: 13}, true},
		{"pre ac post", text.Span{Start: 4, End: 6}, true},
		{"pre  post", text.Span{Start: 4, End: 4}, false},
		{"preab post", text.Span{Start: 4, End: 7}, false},
	} {
		got, ok := reconcileFindScope(source, tc.after, text.Span{Start: 4, End: 7})
		if ok != tc.valid || ok && got != tc.want {
			t.Errorf("after=%q scope=%+v valid=%v want=%+v/%v", tc.after, got, ok, tc.want, tc.valid)
		}
	}
}

func TestFindBarLeavesVisibleMatchAndLongReadWritePositionClear(t *testing.T) {
	for _, count := range []int{0, 2000} {
		state, driver := testDriver(t)
		source := strings.Repeat("Paragraph filler\n\n", count) + "Needle body\n\nTail\n"
		state.session.Current().Replace(source)
		if err := driver.Resize(740, 500); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, readModeID)
		openDocumentFind(state)
		state.find.input.Editor.Insert("Needle")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if len(state.find.matches) != 1 || state.sourceLocation != nil {
			t.Fatalf("count=%d visible search opened raw source: %+v", count, state.sourceLocation)
		}
		match := state.find.visual[0]
		y := state.previewRect.Y + renderedFindMatchTop(state.preview.blocks, match) - state.previewScroll
		if y < state.find.rect.Y+state.find.rect.Height || y > state.previewRect.Y+state.previewRect.Height {
			t.Fatalf("count=%d result y=%v under find=%+v preview=%+v scroll=%v", count, y, state.find.rect, state.previewRect, state.previewScroll)
		}
		closeDocumentFind(state)
		before := state.preview.blocks[count].top - state.previewScroll
		state.cmdReg().setViewMode(renderedMode)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		after := state.preview.blocks[count].top - state.previewScroll
		if after-before > 80 || before-after > 80 || state.session.Current().Text() != source {
			t.Fatalf("count=%d read/write jump: before=%v after=%v", count, before, after)
		}
	}
}

func TestWholeWordFindUsesUnicodeAndEmojiBoundariesInSourceAndRendered(t *testing.T) {
	for _, rendered := range []bool{false, true} {
		state, driver := testDriver(t)
		const source = "name names 名字 名字后 😀 😀️ 👩‍💻 **name**\n"
		state.session.Current().Replace(source)
		if rendered {
			clickID(t, driver, renderedModeID)
		} else {
			clickID(t, driver, editModeID)
		}
		openDocumentFind(state)
		state.find.engine.WholeWord = true
		for _, tc := range []struct {
			query string
			count int
		}{{"name", 2}, {"名字", 1}, {"😀", 1}, {"👩", 0}, {"👩‍💻", 1}} {
			state.find.input.Editor.SetSelection(text.Range{End: state.find.input.Editor.RuneCount()})
			state.find.input.Editor.Insert(tc.query)
			syncDocumentFind(state)
			if len(state.find.matches) != tc.count {
				t.Fatalf("rendered=%v query=%q matches=%v want=%d", rendered, tc.query, state.find.matches, tc.count)
			}
		}
	}
}

func TestWholeWordReplaceAllPreservesGraphemeClustersAndUndo(t *testing.T) {
	const flag = "\U0001F3F4\U000E0067\U000E0062\U000E007F"
	source := "name " + flag + " name\r\nnext name\r\n"
	original := append([]byte{0xef, 0xbb, 0xbf}, []byte(source)...)
	path := filepath.Join(t.TempDir(), "grapheme-replace.md")
	if err := os.WriteFile(path, original, 0640); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, sourceID)
	clickID(t, driver, findDocumentID)
	state.find.engine.WholeWord = true
	setQuery := func(query string) {
		t.Helper()
		state.find.input.Editor.SetSelection(text.Range{End: state.find.input.Editor.RuneCount()})
		state.find.input.Editor.Insert(query)
		syncDocumentFind(state)
	}
	setQuery("\U0001F3F4")
	if len(state.find.matches) != 0 {
		t.Fatalf("partial emoji tag cluster matched: %v", state.find.matches)
	}
	setQuery("\r")
	if len(state.find.matches) != 0 {
		t.Fatalf("half of CRLF pair matched: %v", state.find.matches)
	}
	setQuery("name")
	if len(state.find.matches) != 3 {
		t.Fatalf("whole-word matches = %v, want 3", state.find.matches)
	}
	clickID(t, driver, replaceInputID)
	if err := driver.Type("名称"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, replaceAllID)
	want := "名称 " + flag + " 名称\r\nnext 名称\r\n"
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("replace all = %q, want %q", got, want)
	}
	if !strings.Contains(state.session.Current().Text(), flag) || strings.Contains(strings.ReplaceAll(state.session.Current().Text(), "\r\n", ""), "\n") {
		t.Fatalf("replace all split emoji cluster or CRLF: %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...)) {
		t.Fatalf("saved bytes lost BOM/CRLF/cluster: %q, err=%v", saved, err)
	}
	if !state.session.Current().Editor.Undo() || state.session.Current().Text() != source {
		t.Fatalf("undo = %q, want %q", state.session.Current().Text(), source)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("undo save bytes = %q, want %q, err=%v", saved, original, err)
	}
}

func TestReadModeFindShowsFlagsWithoutReplaceControls(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Target target targets\n")
	clickID(t, driver, readModeID)
	openDocumentFind(state)
	state.find.input.Editor.Insert("target")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{findCaseID, findRegexID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("read mode hides find flag %v", id)
		}
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == replaceOneID || hit.ID == replaceAllID || hit.ID == replaceInputID {
			t.Fatal("read mode exposes replacement")
		}
	}
	if state.session.Current().Text() != "Target target targets\n" || utf8.RuneCountInString(state.find.input.Editor.String()) != 6 {
		t.Fatal("find flags changed source")
	}
}
