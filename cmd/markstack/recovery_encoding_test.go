package main

import (
	"bytes"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryObservesRawOnlyHistoryTransition(t *testing.T) {
	state := syncSafetyModel(t)
	dir := state.session.Root
	path := filepath.Join(dir, "raw.md")
	original := []byte{0x80, '|', 0x80}
	first := []byte{0xa2, 0xe3, '|', 0x80}
	latest := []byte{0x80, '|', 0xa2, 0xe3}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	store := session.RecoveryStore{Path: filepath.Join(dir, "private", "recovery.json")}
	if err = state.enableRecovery(store); err != nil {
		t.Fatal(err)
	}
	defer state.stopRecovery()
	if err = doc.RestoreEncodedSnapshot(first); err != nil {
		t.Fatal(err)
	}
	if err = state.flushRecovery(); err != nil {
		t.Fatal(err)
	}
	rev := state.persistence.recoveryWriter.revision.Load()
	if err = doc.RestoreEncodedSnapshot(latest); err != nil {
		t.Fatal(err)
	}
	if got, e := doc.EncodeCurrent(); e != nil || !bytes.Equal(got, latest) {
		t.Fatalf("setup current %x %v", got, e)
	}
	if err = state.flushRecovery(); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	restored := session.New()
	if err = restored.RestoreRecovery(loaded); err != nil {
		t.Fatal(err)
	}
	got, err := restored.Current().EncodeCurrent()
	if err != nil || !bytes.Equal(got, latest) {
		t.Fatalf("writer revision %d -> %d; recovered stale %x; latest %x; err=%v", rev, state.persistence.recoveryWriter.revision.Load(), got, latest, err)
	}
	for _, step := range []struct {
		name string
		move func() bool
		want []byte
	}{{"Undo", doc.Editor.Undo, first}, {"Redo", doc.Editor.Redo, latest}} {
		t.Run(step.name, func(t *testing.T) {
			if !step.move() {
				t.Fatal("history not available")
			}
			if err := state.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			snapshot, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			restarted := session.New()
			if err = restarted.RestoreRecovery(snapshot); err != nil {
				t.Fatal(err)
			}
			raw, err := restarted.Current().EncodeCurrent()
			if err != nil || !bytes.Equal(raw, step.want) {
				t.Fatalf("history transition not journaled: %x want %x %v", raw, step.want, err)
			}
		})
	}

}

func TestLocalHistoryUTF16IntoUTF8DecodesBeforeEditing(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	if err := os.WriteFile(path, []byte("current\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.Open(path); err != nil {
		t.Fatal(err)
	}
	state.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(t.TempDir(), "history")}
	raw, err := workspace.EncodeText("中文 old\r\n", workspace.EncodingUTF16LE, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.persistence.snapshots.Record(path, raw); err != nil {
		t.Fatal(err)
	}
	state.openLocalHistory()
	if state.panels.localHistory.previewText != "中文 old\r\n" {
		t.Fatalf("preview=%q", state.panels.localHistory.previewText)
	}
	if !state.restoreLocalSnapshot(0) {
		t.Fatal(state.message)
	}
	d := state.session.Current()
	if d.Text() != "中文 old\n" || strings.ContainsRune(d.Text(), 0) {
		t.Fatalf("restored=%q", d.Text())
	}
	if !d.Editor.Undo() || d.Text() != "current\n" {
		t.Fatal("missing history restore Undo")
	}
}

func TestLocalHistoryRejectsAmbiguousUTF16WithoutBOM(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	if err := os.WriteFile(path, []byte("current\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.Open(path); err != nil {
		t.Fatal(err)
	}
	state.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(t.TempDir(), "history")}
	raw, err := workspace.EncodeText("Old", workspace.EncodingUTF16LE, false)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := state.persistence.snapshots.Record(path, []byte("Old"))
	if err != nil {
		t.Fatal(err)
	}
	// History bytes can come from an older writer or an external restore.
	matches, err := filepath.Glob(filepath.Join(state.persistence.snapshots.Dir, "*", entry.ID+".snap"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("history fixture paths=%v err=%v", matches, err)
	}
	if err := os.WriteFile(matches[0], raw, 0600); err != nil {
		t.Fatal(err)
	}
	state.openLocalHistory()
	if state.restoreLocalSnapshot(0) || state.session.Current().Text() != "current\n" {
		t.Fatalf("ambiguous snapshot modified UTF-8 document: %q", state.session.Current().Text())
	}
}
