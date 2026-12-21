package main

import (
	"bytes"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestLiveInlineSaveCommitsDraftWithoutEnter(t *testing.T) {
	state, driver, path, source := renderedSourceCollisionFixture(t, "$x+y$\n\n尾行\n", false, 1000)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("甲"); err != nil {
		t.Fatal(err)
	}
	if live := state.rich.revealState.live; live == nil || !live.dirty {
		t.Fatal("typing did not leave a pending inline draft")
	}
	expected := bytes.Replace(source, []byte("$x+y$"), []byte("$x甲+y$"), 1)
	expectRenderedCollisionSave(t, state, driver, path, expected)
	if state.rich.revealState.live != nil {
		t.Error("the saved inline draft was left active")
	}
}

func TestLiveInlineNavigationCommitsBeforeChangingTab(t *testing.T) {
	state, driver := liveTestDriver(t, "$x+y$\n")
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	if state.hasCommittedProjectionFor(state.session.Current()) {
		t.Error("revealing existing syntax without typing is not an edit")
	}
	if err := driver.SelectText(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("甲"); err != nil {
		t.Fatal(err)
	}
	if !state.hasCardDraft() {
		t.Error("pending inline changes are invisible to the document close guard")
	}
	if !state.prepareDocumentNavigation() {
		t.Fatal("valid inline draft blocked navigation")
	}
	if got := state.session.Current().Text(); got != "$x甲+y$\n" {
		t.Errorf("navigation left the draft behind, document = %q", got)
	}
}

func TestLiveInlineStaleDraftBlocksNavigation(t *testing.T) {
	state, driver := liveTestDriver(t, "$x+y$\n")
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("甲"); err != nil {
		t.Fatal(err)
	}
	view := state.rich.input.String()
	if err := driver.Compose("zhong"); err != nil {
		t.Fatal(err)
	}
	document := state.session.Current()
	if err := document.EditRange(0, 0, "other "); err != nil {
		t.Fatal(err)
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil || state.rich.richComposing() {
		t.Fatalf("source conflict prevented canceling preedit: %v", err)
	}
	if surfaces(state).FlushDraft() {
		t.Fatal("stale draft must not be discarded when the source changed")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertLiveDraftKept(t, state, view, "other $x+y$\n")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.live != nil || document.Text() != "other $x+y$\n" {
		t.Fatal("explicitly discarding a stale draft did not preserve the new source")
	}
}

func TestLiveInlineUndoRedoStaysInDraft(t *testing.T) {
	state, driver := liveTestDriver(t, "$x+y$\n")
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("甲"); err != nil {
		t.Fatal(err)
	}
	m1Shortcut(t, driver, primaryModifier(), 'z')
	assertLiveDraftKept(t, state, "$x+y$", "$x+y$\n")
	if state.rich.revealState.live.dirty {
		t.Fatal("undoing the only draft edit left the close guard dirty")
	}
	m1Shortcut(t, driver, primaryModifier()|gfx.ModifierShift, 'z')
	assertLiveDraftKept(t, state, "$甲x+y$", "$x+y$\n")
	if !state.rich.revealState.live.dirty {
		t.Fatal("redo lost the draft's dirty flag")
	}
}

func TestLiveInlineUnchangedLinkDoesNotBlockQuit(t *testing.T) {
	state, driver := liveTestDriver(t, "[首页](https://example.org)\n")
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	liveAltEnter(t, state)
	if state.rich.revealState.live == nil || state.hasCommittedProjectionFor(state.session.Current()) {
		t.Fatal("revealing a URL without typing should not mark the document as edited")
	}
}

func TestLiveInlineIMEUpdatesLinkAndCommitsHistoryOnce(t *testing.T) {
	state, driver := liveTestDriver(t, "[入口](old)\n")
	if err := driver.SelectText(1, 1); err != nil {
		t.Fatal(err)
	}
	liveAltEnter(t, state)
	if err := driver.SelectText(5, 8); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("xin"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "[入口](新)\n" {
		t.Fatalf("wrong document after IME commit: %q", got)
	}
	if link, ok := activeInlineLink(state); !ok || link.address != "新" || link.label != "入口" {
		t.Fatalf("link action would use stale target after IME commit: %+v", link)
	}
	m1Shortcut(t, driver, primaryModifier(), 'z')
	if got := state.session.Current().Text(); got != "[入口](old)\n" {
		t.Fatalf("IME commit not undone in one step: %q", got)
	}
}

func TestLiveInlineOutsideEditCannotResetUndoOrReplaceSurroundingText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		at    int
		event app.TextEvent
	}{
		{"backspace", 3, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward}},
		{"delete", 9, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteForward}},
		{"word-backward", 3, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteWordBackward}},
		{"word-forward", 9, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteWordForward}},
		{"line-start", 5, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteToLineStart}},
		{"line-end", 5, app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteToLineEnd}},
		{"replacement", 5, app.TextEvent{Kind: app.TextInsert, HasReplacement: true, Replacement: app.TextRange{Start: 2, End: 4}, Text: "外"}},
		{"marked-replacement", 5, app.TextEvent{Kind: app.TextSetMarked, HasReplacement: true, Replacement: app.TextRange{Start: 8, End: 10}, Text: "wai"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const source = "你好 $x+y$ 世界\n"
			state, driver := liveTestDriver(t, source)
			if err := driver.SelectText(4, 4); err != nil {
				t.Fatal(err)
			}
			if err := driver.SelectText(5, 5); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("甲"); err != nil {
				t.Fatal(err)
			}
			if err := driver.SelectText(tc.at, tc.at); err != nil {
				t.Fatal(err)
			}
			if _, err := state.onRenderedTextEvent(tc.event); err != nil {
				t.Fatal(err)
			}
			assertLiveDraftKept(t, state, "你好 $x甲+y$ 世界", source)
			if state.rich.input.Caret() != tc.at || state.rich.richComposing() {
				t.Fatal("rejected replacement changed caret or marked text")
			}
			m1Shortcut(t, driver, primaryModifier(), 'z')
			assertLiveDraftKept(t, state, "你好 $x+y$ 世界", source)
		})
	}
}
