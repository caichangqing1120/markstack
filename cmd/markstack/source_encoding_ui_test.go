package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestTagChangesetPreservesLegacyAliasesAndMixedNewlines(t *testing.T) {
	for _, opened := range []bool{false, true} {
		name := "closed"
		if opened {
			name = "open"
		}
		t.Run(name, func(t *testing.T) {
			dir := canonicalTestDir(t)
			path := filepath.Join(dir, "note.md")
			raw := append([]byte{0x80, ' ', 0xa2, 0xe3, '\r', '\n'}, []byte("#old\nKeep\r\n")...)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			t.Cleanup(state.shutdownBackground)
			m5OpenWorkspace(t, driver, dir)
			if opened && !state.openFile(path) {
				t.Fatal(state.message)
			}
			state.applyTagRenameToChangeset("old", "new")
			if !state.panels.changeset.open || len(state.panels.changeset.items) != 1 {
				t.Fatal("tag refactor did not expose the legacy document")
			}
			if err := state.applySingleChangesetFile(state.panels.changeset.items[0]); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			want := bytes.Replace(raw, []byte("#old"), []byte("#new"), 1)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("tag rename rewrote untouched encoded bytes or newlines: got %x, want %x, err=%v", got, want, err)
			}
		})
	}
}

func TestEncodingReopenControlsKeepDirtyDraftAndSourceBytes(t *testing.T) {
	path := filepath.Join(canonicalTestDir(t), "legacy.md")
	raw := append([]byte{0x80}, []byte(" original\r\n")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.cmdReg().execute(cmdIDFileEncoding)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, controlTree.ID(page, "reopen-encoding-GBK"))
	doc := state.session.Current()
	if doc.Encoding() != workspace.EncodingGBK || !doc.EncodingExplicit() || doc.Dirty() {
		t.Fatal("reopening did not apply explicit encoding without changing source")
	}
	if err := doc.EditRange(len(doc.Text()), len(doc.Text()), " draft"); err != nil {
		t.Fatal(err)
	}
	before := doc.Text()
	state.reopenDocumentEncoding(workspace.EncodingUTF8)
	if doc.Text() != before || !doc.Dirty() || doc.Encoding() != workspace.EncodingGBK {
		t.Fatal("encoding reopen discarded the dirty draft")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("reopening changed the original file")
	}
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.SetMarkedText("preedit", text.Range{})
	called := false
	state.saveUTF8CopyWithPicker(func(app.SaveFileOptions) (string, error) {
		called = true
		return "", app.ErrCanceled
	})
	if called || !doc.Composing() || doc.Editor.CommittedString() != before {
		t.Fatal("UTF-8 copy entered a picker or committed an active composition")
	}
	doc.Editor.CancelComposition()
	state.saveUTF8CopyWithPicker(func(options app.SaveFileOptions) (string, error) {
		if options.SuggestedName != "legacy-utf8.md" {
			t.Errorf("UTF-8 copy suggested name=%q", options.SuggestedName)
		}
		return "", app.ErrCanceled
	})
}

func TestTagChangesetRejectsByteOnlyDiskChange(t *testing.T) {
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "note.md")
	raw := append([]byte{0x80, ' '}, []byte("#old\n")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	m5OpenWorkspace(t, driver, dir)
	state.applyTagRenameToChangeset("old", "new")
	if len(state.panels.changeset.items) != 1 {
		t.Fatal("tag refactor did not produce a proposal")
	}
	changed := append([]byte{0xa2, 0xe3, ' '}, []byte("#old\n")...)
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := state.applySingleChangesetFile(state.panels.changeset.items[0]); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("byte-only baseline change was not rejected: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, changed) {
		t.Fatal("rejected proposal changed the file")
	}
}

func TestWikiLinkRenamePreservesLegacyAliasBytes(t *testing.T) {
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "index.md")
	oldPath, newPath := filepath.Join(dir, "old.md"), filepath.Join(dir, "new.md")
	raw := append([]byte{0x80, ' ', 0xa2, 0xe3, '\r', '\n'}, []byte("[Read](old.md)\n")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("# Target\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	m5OpenWorkspace(t, driver, dir)
	state.rewriteWorkspaceMarkdownLinks(oldPath, newPath)
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, bytes.Replace(raw, []byte("old.md"), []byte("new.md"), 1)) {
		t.Fatal("link rewrite changed source bytes outside the destination")
	}
}

func TestLocalHistoryPreservesEncodedSnapshotsAndUndo(t *testing.T) {
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "note.md")
	raw := append([]byte{0x80, ' ', 0xa2, 0xe3}, []byte(" old\r\n")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(canonicalTestDir(t), "history")}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	doc := state.session.Current()
	state.persistence.recordLocalSnapshot(doc)
	entries := state.persistence.snapshots.List(path)
	if len(entries) != 1 {
		t.Fatal("history did not record the document")
	}
	if got, err := state.persistence.snapshots.Load(path, entries[0].ID); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("local history did not keep the document's original encoding and bytes")
	}
	start := strings.Index(doc.Text(), "old")
	if err := doc.EditRange(start, start+3, "new"); err != nil {
		t.Fatal(err)
	}
	state.openLocalHistory()
	if !strings.Contains(state.panels.localHistory.previewText, "€ € old") {
		t.Fatal("history preview did not decode the original bytes")
	}
	if !state.restoreLocalSnapshot(0) {
		t.Fatal(state.message)
	}
	if got, err := doc.EncodeCurrent(); err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("history restore changed untouched alias bytes: %v", err)
	}
	if !doc.Editor.Undo() {
		t.Fatal("history restore did not leave one Undo action")
	}
	if got, err := doc.EncodeCurrent(); err != nil || !bytes.Equal(got, bytes.Replace(raw, []byte("old"), []byte("new"), 1)) {
		t.Fatalf("Undo lost the version before restoring: %v", err)
	}
}

func TestQuickCaptureAppendsToEncodedDailyNote(t *testing.T) {
	dir := canonicalTestDir(t)
	now := time.Date(2026, 12, 10, 9, 42, 0, 0, time.Local)
	path := filepath.Join(dir, session.DailyNoteRelativePath(now))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	raw := append([]byte{0x80, ' ', 0xa2, 0xe3}, []byte(" old\r\n")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.session.Root, state.aux.dailyNoteClock = dir, now
	state.openQuickCaptureModal()
	state.quickCapture.editor.Insert("fixture capture")
	if !state.commitQuickCapture(false) {
		t.Fatal("quick capture could not append to an encoded daily note")
	}
	want := append(bytes.Clone(raw), []byte("- 09:42 fixture capture\r\n")...)
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Fatal("capture changed existing bytes or used the wrong append encoding/newline")
	}
}

func TestLegacyEncodingDocumentInfoShowsActualEncoding(t *testing.T) {
	path := filepath.Join(canonicalTestDir(t), "note.md")
	raw, err := workspace.EncodeText("# Document\r\n", workspace.EncodingUTF16LE, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, statusStatsID)
	if !hasText(driver, "UTF-16 LE BOM") {
		t.Fatal("document info reports a UTF-16 document as UTF-8")
	}
	if _, ok := state.cmdReg().spec(commandID("file.encoding")); !ok {
		t.Fatal("document encoding controls have no File menu/palette command")
	}
}

func TestLegacyEncodingSaveFailureExposesUTF8Copy(t *testing.T) {
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "legacy.md")
	raw := append([]byte{0x80}, []byte(" original\r\n")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if err := state.session.ReopenEncoding(state.session.Active, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	doc := state.session.Current()
	end := len(doc.Text())
	if err := doc.EditRange(end, end, "🙂"); err != nil {
		t.Fatal(err)
	}
	want := doc.Editor.CommittedString()
	state.saveActiveWithPicker(false, func(app.SaveFileOptions) (string, error) {
		t.Fatal("ordinary save unexpectedly opened a picker")
		return "", app.ErrCanceled
	})
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	copyID := controlTree.ID(page, "status-utf8-copy")
	found := false
	for _, hit := range driver.Snapshot().Hits {
		found = found || hit.ID == copyID && !hit.Disabled
	}
	if !found {
		t.Fatal("unrepresentable save offers no persistent UTF-8 copy action")
	}
	destination := filepath.Join(dir, "utf8-copy.md")
	if err := driver.QueueSaveFile(destination, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, copyID)
	if got, err := os.ReadFile(destination); err != nil || string(got) != want {
		t.Fatalf("explicit UTF-8 copy did not preserve the current draft: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) || doc.Path != path || !doc.Dirty() {
		t.Fatal("copying changed the original file, original identity, or dirty draft")
	}
}

func TestCrossCellCompositionBlocksGlobalSaveAndEncodingCopy(t *testing.T) {
	path := filepath.Join(canonicalTestDir(t), "note.md")
	raw := []byte("keep\n")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	document := state.session.Current()
	if err := document.EditRange(0, 0, "draft "); err != nil {
		t.Fatal(err)
	}
	input := text.NewEditor("selected")
	input.SetMarkedText("preedit", text.Range{})
	state.selection = renderedSelection{active: true, documentID: document.ID, source: document.Text(), tableText: &tableTextSelection{input: input}}
	if !state.documentComposing(document) {
		t.Fatal("global save boundary does not recognize cross-cell IME")
	}
	state.saveActiveWithPicker(false, nil)
	state.saveUTF8CopyWithPicker(func(app.SaveFileOptions) (string, error) {
		t.Fatal("encoding copy entered a picker during cross-cell IME")
		return "", nil
	})
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) || !document.Dirty() || !input.CompositionActive() {
		t.Fatal("save changed disk, cleared the dirty draft, or committed cross-cell IME")
	}
}
