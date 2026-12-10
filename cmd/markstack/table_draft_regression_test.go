package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/session"
)

func rejectedTableDraft(t *testing.T) (*model, *app.Driver, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(dir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(dir, "session.json"))
	path := filepath.Join(dir, "table.md")
	source := []byte("\xef\xbb\xbf| A | B |\r\n| --- | --- |\r\n| `old` | keep &amp; raw |\r\n")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.Type("\nnext"); err != nil {
		t.Fatal(err)
	}
	if !state.hasCardDraft() || state.session.Current().Dirty() || !strings.Contains(state.message, "无法校验") {
		t.Fatalf("fixture did not retain a rejected draft: source=%q input=%q message=%q", state.session.Current().Text(), state.table.input.String(), state.message)
	}
	return state, driver, path, source
}

func TestRejectedTableDraftStopsRepaintingAndCanBeCorrected(t *testing.T) {
	state, driver, _, _ := rejectedTableDraft(t)
	input := state.table.input
	before := app.TextStateOf(input)
	settled := false
	for range 12 {
		select {
		case <-driver.Wakes():
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		default:
			settled = true
		}
		if settled {
			break
		}
	}
	if !settled {
		t.Fatal("unchanged rejected draft keeps requesting repaints")
	}
	if app.TextStateOf(input) != before || state.table.input != input {
		t.Fatal("settling discarded or replaced the rejected input")
	}
	if err := driver.SelectText(0, input.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("fixed"); err != nil {
		t.Fatal(err)
	}
	if state.hasCardDraft() || !strings.Contains(state.session.Current().Text(), "| `fixed` | keep &amp; raw |\r\n") {
		t.Fatalf("correcting the rejected input did not commit: source=%q message=%q", state.session.Current().Text(), state.message)
	}
}

func TestRejectedTableDraftIsNotReportedSaved(t *testing.T) {
	state, _, _, _ := rejectedTableDraft(t)
	if label, saved := autoSaveStatusDisplay(state); saved || strings.Contains(label, "已保存") || strings.Contains(label, "Saved") {
		t.Fatalf("rejected input was reported saved: %q / %v", label, saved)
	}
}

func TestRejectedTableDraftQuitRequiresDecision(t *testing.T) {
	for _, testcase := range []struct {
		name     string
		decision session.Decision
		untitled bool
	}{
		{"saved/cancel", session.Cancel, false},
		{"saved/discard", session.Discard, false},
		{"untitled/cancel", session.Cancel, true},
		{"untitled/discard", session.Discard, true},
	} {
		t.Run(testcase.name, func(t *testing.T) {
			state, driver, path, source := rejectedTableDraft(t)
			current, input := state.session.Current(), state.table.input
			if testcase.untitled {
				current.Path = ""
			}
			input.SetSelection(text.Range{Start: input.RuneCount(), End: 1})
			before := app.TextStateOf(input)
			recovery := state.session.RecoverySnapshot()
			allowed := 0
			state.requestClose(func() { allowed++ })
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if p := state.session.Pending(); p == nil || p.Action != session.Quit || p.Document != current || allowed != 0 {
				t.Fatalf("rejected draft bypassed Quit confirmation: pending=%+v allowed=%d", p, allowed)
			}
			state.requestClose(func() { allowed += 100 })
			state.resolveWithSavePicker(session.Save, func(app.SaveFileOptions) (string, error) {
				t.Fatal("rejected draft opened a Save As picker")
				return "", nil
			})
			if state.session.Pending() == nil || allowed != 0 {
				t.Fatal("Save falsely approved an uncommitted table draft")
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, source) {
				t.Fatalf("rejected Save changed disk bytes: %q / %v", data, err)
			}
			control := cancelConfirmID
			if testcase.decision == session.Discard {
				control = discardConfirmID
			}
			clickID(t, driver, control)
			if state.session.Pending() != nil || state.allowClose != nil {
				t.Fatal("Quit decision left a pending transition")
			}
			wantAllowed := 0
			if testcase.decision == session.Discard {
				wantAllowed = 1
			}
			if allowed != wantAllowed || state.table.input != input || app.TextStateOf(input) != before || !reflect.DeepEqual(state.session.RecoverySnapshot(), recovery) {
				t.Fatal("Quit changed the draft or invoked the wrong close callback")
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, source) {
				t.Fatal("Quit decision changed the original file")
			}
			if testcase.decision == session.Cancel {
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if driver.Snapshot().Focused != tableInputID {
					t.Fatal("Cancel did not restore editing focus to the retained draft")
				}
			}
		})
	}
}

func TestRenderedTableInlineSeparatorEditSavesAndQuits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(dir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(dir, "session.json"))
	path := filepath.Join(dir, "inline.md")
	source := []byte("\xef\xbb\xbf| A | B |\r\n| --- | --- |\r\n| keep &amp; raw | `/enterprise/vin/auth`、`/enterprise/vin/pay` |\r\n\r\nTail **untouched**\r\n")
	want := []byte("\xef\xbb\xbf| A | B |\r\n| --- | --- |\r\n| keep &amp; raw | `/enterprise/vin/auth`,`/enterprise/vin/pay` |\r\n\r\nTail **untouched**\r\n")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.SelectText(20, 21); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(","); err != nil {
		t.Fatal(err)
	}
	if state.hasCardDraft() || state.session.Current().Text() != string(want[3:]) {
		t.Fatalf("separator edit was rejected or damaged source: %q / %q", state.session.Current().Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != string(source[3:]) {
		t.Fatal("Undo did not restore the original inline markers")
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("Save changed BOM, CRLF, inline markers or untouched bytes: %q / %v", data, err)
	}
	allowed := 0
	state.requestClose(func() { allowed++ })
	if allowed != 1 || state.session.Pending() != nil {
		t.Fatal("the saved separator edit still blocks Quit")
	}
}

func TestRejectedTableDraftInDetachedWindowBlocksParentQuit(t *testing.T) {
	child, _, _, _ := rejectedTableDraft(t)
	parent, _ := testDriver(t)
	parent.runtime.detachedWindows = []detachedWindowEntry{{state: child}}
	allowed := false
	parent.requestClose(func() { allowed = true })
	if allowed || !strings.Contains(parent.message, "独立窗口") {
		t.Fatalf("parent ignored its child window's rejected input: allowed=%v message=%q", allowed, parent.message)
	}
}

func TestRejectedTableDraftKeepsMultiDocumentQuitOrder(t *testing.T) {
	state, _, _, _ := rejectedTableDraft(t)
	current, input := state.session.Current(), state.table.input
	earlier := state.session.NewDocument()
	earlier.Editor.Insert("earlier draft")
	later := state.session.NewDocument()
	later.Editor.Insert("later draft")
	state.session.Tabs = []*session.Document{earlier, current, later}
	state.session.Active = 1
	allowed := 0
	state.requestClose(func() { allowed++ })
	if p := state.session.Pending(); p == nil || p.Document != earlier {
		t.Fatal("Quit did not confirm the earlier document first")
	}
	state.resolve(session.Discard)
	if p := state.session.Pending(); p == nil || p.Document != current {
		t.Fatal("Quit skipped the clean document's rejected draft")
	}
	state.resolve(session.Save)
	if p := state.session.Pending(); p == nil || p.Document != current || allowed != 0 || state.table.input != input {
		t.Fatal("Save skipped or replaced the rejected draft")
	}
	state.resolve(session.Discard)
	if p := state.session.Pending(); p == nil || p.Document != later {
		t.Fatal("Quit did not continue to the later document")
	}
	state.resolve(session.Discard)
	if state.session.Pending() != nil || allowed != 1 {
		t.Fatal("Quit did not finish exactly once after all decisions")
	}
}
