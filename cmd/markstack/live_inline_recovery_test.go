package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestLiveInlineRecoveryIncludesTypedDraftButNeverMarkedText(t *testing.T) {
	for _, enc := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE} {
		t.Run(enc.String(), func(t *testing.T) {
			root := t.TempDir()
			filename := filepath.Join(root, "draft.md")
			store := session.RecoveryStore{Path: filepath.Join(root, "journal", "recovery.json")}
			const source = "$x+y$\r\n\r\n保留原文\r\n"
			const want = "$x未保存+y$\r\n\r\n保留原文\r\n"
			old, err := workspace.EncodeText(source, enc, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filename, old, 0600); err != nil {
				t.Fatal(err)
			}
			s, d := testDriver(t)
			if err := s.enableRecovery(store); err != nil {
				t.Fatal(err)
			}
			defer s.stopRecovery()
			if !s.openFile(filename) {
				t.Fatal(s.message)
			}
			s.mode = renderedMode
			if err := d.Resize(1000, 720); err != nil {
				t.Fatal(err)
			}
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(1, 1); err != nil {
				t.Fatal(err)
			}
			if err := d.SelectText(2, 2); err != nil {
				t.Fatal(err)
			}
			if err := d.Type("未保存"); err != nil {
				t.Fatal(err)
			}
			if err := d.Compose("pinyin"); err != nil {
				t.Fatal(err)
			}
			if !s.rich.richComposing() || s.session.Current().Text() != source {
				t.Fatal("preedit or draft changed the document")
			}
			if err := s.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			snap, err := store.Load()
			if err != nil || len(snap.Drafts) != 1 || snap.Drafts[0].Body != want {
				t.Fatalf("journal lost draft or included preedit: drafts=%+v err=%v", snap.Drafts, err)
			}
			restarted := session.New()
			if err := restarted.RestoreRecovery(snap); err != nil {
				t.Fatal(err)
			}
			got, err := restarted.Current().EncodeCurrent()
			expected, _ := workspace.EncodeText(want, enc, true)
			if err != nil || !bytes.Equal(got, expected) {
				t.Fatalf("recovered %x want %x err=%v", got, expected, err)
			}
			if b, err := os.ReadFile(filename); err != nil || !bytes.Equal(b, old) {
				t.Fatalf("journal changed source %x %v", b, err)
			}
			if _, err := s.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
				t.Fatal(err)
			}
			if err := d.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if err := s.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			snap, err = store.Load()
			if err != nil || len(snap.Drafts) != 0 {
				t.Fatalf("canceled draft still on disk %+v %v", snap.Drafts, err)
			}
		})
	}
}

func TestLiveInlineRejectedInputPreservesJournalAndHistory(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event app.TextEvent
	}{
		{"paste-lf", app.TextEvent{Kind: app.TextPaste, Text: "first\nsecond"}},
		{"paste-crlf", app.TextEvent{Kind: app.TextPaste, Text: "first\r\nsecond"}},
		{"native-insert", app.TextEvent{Kind: app.TextInsert, Text: "\n"}},
		{"marked", app.TextEvent{Kind: app.TextSetMarked, Text: "one\ntwo"}},
		{"nul", app.TextEvent{Kind: app.TextPaste, Text: "one\x00two"}},
		{"invalid-utf8", app.TextEvent{Kind: app.TextInsert, Text: "\xff"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const source = "$x+y$\r\n\r\n保留原文\r\n"
			state, driver := liveTestDriver(t, source)
			store := session.RecoveryStore{Path: filepath.Join(t.TempDir(), "journal", "recovery.json")}
			if err := state.enableRecovery(store); err != nil {
				t.Fatal(err)
			}
			defer state.stopRecovery()
			if err := driver.SelectText(1, 1); err != nil {
				t.Fatal(err)
			}
			if err := driver.SelectText(2, 2); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("甲"); err != nil {
				t.Fatal(err)
			}
			if err := state.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			before := state.rich.input.Selection()
			if _, err := state.onRenderedTextEvent(tc.event); err != nil {
				t.Fatal(err)
			}
			if err := state.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			journal, err := store.Load()
			if err != nil || len(journal.Drafts) != 1 || journal.Drafts[0].Body != "$x甲+y$\r\n\r\n保留原文\r\n" {
				t.Fatalf("rejected edit replaced last recoverable input: %+v err=%v", journal.Drafts, err)
			}
			assertLiveDraftKept(t, state, "$x甲+y$", source)
			if state.rich.input.Selection() != before || state.rich.richComposing() || state.message == "" {
				t.Fatalf("rejection lost caret or did not explain why: selection=%v message=%q", state.rich.input.Selection(), state.message)
			}
			m1Shortcut(t, driver, primaryModifier(), 'z')
			assertLiveDraftKept(t, state, "$x+y$", source)
			m1Shortcut(t, driver, primaryModifier()|gfx.ModifierShift, 'z')
			if !state.prepareDocumentNavigation() || state.session.Current().Text() != "$x甲+y$\r\n\r\n保留原文\r\n" {
				t.Fatalf("valid draft no longer commits: %q", state.session.Current().Text())
			}
		})
	}
}

func TestLiveInlineNonIMEEventsCannotCommitMarkedText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event app.TextEvent
	}{
		{"selection", app.TextEvent{Kind: app.TextSetSelection, Selection: app.TextRange{Start: 1, End: 1}}},
		{"move", app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextMoveRight}},
		{"select-all", app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}},
		{"backspace", app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward}},
		{"paste", app.TextEvent{Kind: app.TextPaste, Text: "outside"}},
		{"undo", app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo}},
		{"return", app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextInsertNewline}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const source = "$x+y$\n"
			state, driver := liveTestDriver(t, source)
			if err := driver.SelectText(1, 1); err != nil {
				t.Fatal(err)
			}
			if err := driver.SelectText(2, 2); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("甲"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Compose("pinyin"); err != nil {
				t.Fatal(err)
			}
			if _, err := state.onRenderedTextEvent(tc.event); err != nil {
				t.Fatal(err)
			}
			if !state.rich.richComposing() || state.session.Current().Text() != source || surfaces(state).FlushDraft() {
				t.Fatalf("non-IME event committed or dropped marked text: document=%q editor=%q", state.session.Current().Text(), state.rich.input.String())
			}
			snap := (sessionDraftProvider{s: state.session, rich: &state.rich}).snapshot()
			if len(snap.Drafts) != 1 || snap.Drafts[0].Body != "$x甲+y$\n" {
				t.Fatalf("expected only committed input in journal: %+v", snap.Drafts)
			}
			if err := driver.Type("拼音"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != "$x甲拼音+y$\n" {
				t.Fatalf("IME commit failed: %q", got)
			}
		})
	}
}
