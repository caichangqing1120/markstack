package main

import (
	"bytes"
	"fmt"
	"github.com/vivaui/viva/text"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
	"os"
	"path/filepath"
	"testing"
)

func TestEncodedBackupRoundTrip(t *testing.T) {
	for _, enc := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingUTF16BE, workspace.EncodingGB18030} {
		t.Run(enc.String(), func(t *testing.T) {
			state := syncSafetyModel(t)
			raw, err := workspace.EncodeText("# 中文\r\n", enc, true)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(state.session.Root, "legacy.md")
			if err = os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			files, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncWorkspace: true})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(files["workspace/legacy.md"], raw) {
				t.Fatal("collection changed bytes")
			}
			blob, err := syncbackup.BuildEncryptedArchive("review-fixture", files)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := syncbackup.ExtractEncryptedArchive("review-fixture", blob)
			if err != nil {
				t.Fatal(err)
			}
			if err = state.syncCoord().applyRestoredFiles(restored); err != nil {
				t.Fatalf("own exported backup cannot restore valid %s document: %v", enc, err)
			}
		})
	}
}

func TestEncodedSyncConflictAcceptsOriginalBytes(t *testing.T) {
	for _, opened := range []bool{false, true} {
		for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingGB18030} {
			t.Run(fmt.Sprintf("%s/open=%v", kind, opened), func(t *testing.T) {
				state := syncSafetyModel(t)
				path := filepath.Join(state.session.Root, "note.md")
				local, err := workspace.EncodeText("Local 中文\r\n", kind, kind == workspace.EncodingUTF16LE)
				if err != nil {
					t.Fatal(err)
				}
				remote, err := workspace.EncodeText("Remote 中文\nKeep\r\n", kind, kind == workspace.EncodingUTF16LE)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, local, 0600); err != nil {
					t.Fatal(err)
				}
				if opened {
					if _, err = state.session.Open(path); err != nil {
						t.Fatal(err)
					}
				}
				state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", LocalBytes: local, RemoteBytes: remote}}
				state.syncCoord().resolveConflict(0, "accept-remote")
				want := remote
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, want) || len(state.sync.conflicts) != 0 {
					t.Fatalf("remote bytes not accepted: got %x want %x conflicts=%d err=%v message=%q", got, remote, len(state.sync.conflicts), err, state.message)
				}
				if opened {
					doc := state.session.Current()
					raw, err := doc.EncodeCurrent()
					if err != nil || !bytes.Equal(raw, want) || doc.Dirty() || doc.VerifyDisk() != nil {
						t.Fatalf("open document not reconciled: %x %v dirty=%v", raw, err, doc.Dirty())
					}
					if !doc.Editor.Undo() {
						t.Fatal("same-encoding remote adoption lost native Undo")
					}
					raw, err = doc.EncodeCurrent()
					if err != nil || !bytes.Equal(raw, local) {
						t.Fatalf("Undo changed original local bytes: %x err=%v", raw, err)
					}
				}
			})
		}
	}
}

func TestSyncConflictCannotOverwriteDraftInAnotherWindow(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	local := []byte("Local\n")
	remote := []byte("Remote\n")
	if err := os.WriteFile(path, local, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.Open(path); err != nil {
		t.Fatal(err)
	}
	peer := newDetachedWindowModel(state)
	t.Cleanup(peer.shutdownBackground)
	peer.session.Root = state.session.Root
	doc, err := peer.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc.Replace("Unsaved peer draft\n")
	state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", LocalBytes: local, RemoteBytes: remote}}
	state.syncCoord().resolveConflict(0, "accept-remote")
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, local) || len(state.sync.conflicts) != 1 || doc.Text() != "Unsaved peer draft\n" {
		t.Fatalf("peer draft conflict was bypassed: disk=%q pending=%d draft=%q err=%v", got, len(state.sync.conflicts), doc.Text(), err)
	}
}
func TestSyncConflictRejectsMalformedRemoteBeforeWrite(t *testing.T) {
	for _, opened := range []bool{false, true} {
		t.Run(fmt.Sprint(opened), func(t *testing.T) {
			state := syncSafetyModel(t)
			path := filepath.Join(state.session.Root, "note.md")
			local := []byte("Local\n")
			if err := os.WriteFile(path, local, 0600); err != nil {
				t.Fatal(err)
			}
			if opened {
				if _, err := state.session.Open(path); err != nil {
					t.Fatal(err)
				}
			}
			state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", LocalBytes: local, RemoteBytes: []byte{0, 1}}}
			state.syncCoord().resolveConflict(0, "accept-remote")
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, local) || len(state.sync.conflicts) != 1 {
				t.Fatalf("malformed remote changed disk=%x pending=%d err=%v", got, len(state.sync.conflicts), err)
			}
		})
	}
}

func TestSyncConflictCrossEncodingReconcilesCleanWindows(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	if err := os.WriteFile(path, []byte("Original\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.session.ReopenEncoding(state.session.Active, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	peer := newDetachedWindowModel(state)
	t.Cleanup(peer.shutdownBackground)
	peer.session.Root = state.session.Root
	other, err := peer.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := workspace.EncodeText("Remote 中文\n", workspace.EncodingUTF16LE, true)
	if err != nil {
		t.Fatal(err)
	}
	state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", RemoteBytes: remote}}
	state.syncCoord().resolveConflict(0, "accept-remote")
	for _, d := range []*session.Document{doc, other} {
		got, err := d.EncodeCurrent()
		if err != nil || !bytes.Equal(got, remote) || d.Dirty() || d.VerifyDisk() != nil {
			t.Fatalf("window retained old encoding or bytes: %x %v dirty=%v", got, err, d.Dirty())
		}
	}
}
func TestSyncConflictKeepsRawOnlyDraft(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	original := []byte{0x80, '|', 0x80}
	draft := []byte{0xa2, 0xe3, '|', 0x80}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = doc.RestoreEncodedSnapshot(draft); err != nil {
		t.Fatal(err)
	}
	state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", RemoteBytes: []byte("Remote")}}
	state.syncCoord().resolveConflict(0, "accept-remote")
	got, err := doc.EncodeCurrent()
	disk, _ := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, draft) || !bytes.Equal(disk, original) || len(state.sync.conflicts) != 1 {
		t.Fatalf("raw-only draft overwritten: draft=%x disk=%x conflicts=%d err=%v", got, disk, len(state.sync.conflicts), err)
	}
}

func TestSyncConflictKeepsOtherWindowActiveProjection(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	if err := os.WriteFile(path, []byte("Local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	peer := newDetachedWindowModel(state)
	t.Cleanup(peer.shutdownBackground)
	peer.session.Root = state.session.Root
	doc, err := peer.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	active := peer.session.NewDocument()
	active.Replace("Other")
	peer.rich = renderedEditor{active: true, documentID: active.ID, source: active.Text(), input: text.NewEditor("Uncommitted projected draft")}
	if !peer.hasCommittedProjectionFor(active) {
		t.Fatal("missing projection fixture")
	}
	state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", RemoteBytes: []byte("Remote\n")}}
	state.syncCoord().resolveConflict(0, "accept-remote")
	if len(state.sync.conflicts) != 0 || doc.Text() != "Remote\n" {
		t.Fatalf("remote not accepted: %s", state.message)
	}
	if peer.session.Current() != active || !peer.hasCommittedProjectionFor(active) || peer.rich.input.CommittedString() != "Uncommitted projected draft" {
		t.Fatal("sync reset another window's unrelated projected draft")
	}
}

func TestSyncConflictAcceptsRemoteBOMExactly(t *testing.T) {
	for _, localBOM := range []bool{false, true} {
		t.Run(fmt.Sprint(localBOM), func(t *testing.T) {
			state := syncSafetyModel(t)
			path := filepath.Join(state.session.Root, "note.md")
			local, _ := workspace.EncodeText("same\r\n", workspace.EncodingUTF8, localBOM)
			remote, _ := workspace.EncodeText("same\n", workspace.EncodingUTF8, !localBOM)
			if err := os.WriteFile(path, local, 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := state.session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			state.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-conflict.md", RemoteBytes: remote}}
			state.syncCoord().resolveConflict(0, "accept-remote")
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, remote) || len(state.sync.conflicts) != 0 || doc.HasBOM() != !localBOM || doc.Newline() != "\n" {
				t.Fatalf("disk=%x want=%x BOM=%v EOL=%q conflicts=%d err=%v", got, remote, doc.HasBOM(), doc.Newline(), len(state.sync.conflicts), err)
			}
		})
	}
}
