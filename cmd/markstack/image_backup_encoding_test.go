package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestEncodedBackupExternalImages(t *testing.T) {
	for _, ext := range []string{".md", ".MD", ".mh", ".MH"} {
		for _, enc := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingUTF16BE, workspace.EncodingGB18030} {
			t.Run(ext+"/"+enc.String(), func(t *testing.T) {
				state := syncSafetyModel(t)
				external := workspace.CleanResolvedPath(t.TempDir())
				data := imagePNG(t, 2, 2)
				asset := filepath.Join(external, "图.png")
				if err := os.WriteFile(asset, data, 0600); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(state.session.Root, "legacy"+ext)
				rel, err := filepath.Rel(state.session.Root, asset)
				if err != nil {
					t.Fatal(err)
				}
				body := "# 中文\r\n\r\n![图](<" + filepath.ToSlash(rel) + ">)\n"
				if workspace.KindOf(path) == workspace.RichHTMLKind {
					body = "<p>中文</p>\r\n<img src=\"" + filepath.ToSlash(rel) + "\" alt=\"图\"/>\n"
				}
				raw, err := workspace.EncodeText(body, enc, enc == workspace.EncodingUTF16LE || enc == workspace.EncodingUTF16BE)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				state.imageHost.cfg.Local = imagehost.LocalConfig{AuthorizedRoots: []string{external}}
				files, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncWorkspace: true, SyncMediaAndRich: true})
				if err != nil {
					t.Fatal(err)
				}
				count := 0
				for name, raw := range files {
					if len(name) > len("workspace/assets/imported/") && name[:len("workspace/assets/imported/")] == "workspace/assets/imported/" {
						count++
						if !bytes.Equal(raw, data) {
							t.Fatal("wrong asset")
						}
					}
				}
				if count != 1 {
					t.Fatalf("%s backup omitted authorized image: %d assets", enc, count)
				}
				projected, err := workspace.DecodeTextAs(files["workspace/legacy"+ext], enc)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains([]byte(projected.Text), []byte(filepath.ToSlash(rel))) {
					t.Fatalf("%s image still references source machine external path", enc)
				}
			})
		}
	}
}

func TestMissingAuthorizedImageDoesNotAbortBackup(t *testing.T) {
	state := syncSafetyModel(t)
	external := workspace.CleanResolvedPath(t.TempDir())
	state.imageHost.cfg.Local = imagehost.LocalConfig{AuthorizedRoots: []string{external}}
	path := filepath.Join(state.session.Root, "note.md")
	relative, err := filepath.Rel(state.session.Root, filepath.Join(external, "gone.png"))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("![missing](<" + filepath.ToSlash(relative) + ">)\n")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	files, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncWorkspace: true, SyncMediaAndRich: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(files["workspace/note.md"], raw) {
		t.Fatal("missing image rewrote document")
	}
}

func TestAuthorizedImageSyncKeepsOriginalDiskBaseline(t *testing.T) {
	state := syncSafetyModel(t)
	external := workspace.CleanResolvedPath(t.TempDir())
	asset := filepath.Join(external, "图.png")
	if err := os.WriteFile(asset, imagePNG(t, 2, 2), 0600); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(state.session.Root, asset)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("![图](<" + filepath.ToSlash(rel) + ">)\n")
	if err := os.WriteFile(filepath.Join(state.session.Root, "note.md"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	state.imageHost.cfg.Local = imagehost.LocalConfig{AuthorizedRoots: []string{external}}
	projected, before, err := state.syncCoord().collectSyncInputs(syncbackup.Config{SyncWorkspace: true, SyncMediaAndRich: true})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(projected["workspace/note.md"], raw) {
		t.Fatal("fixture did not project external image")
	}
	if !bytes.Equal(before["workspace/note.md"], raw) {
		t.Fatal("sync baseline was rewritten")
	}
	if err := syncbackup.VerifyInputs(state.session.Root, before, map[string][]byte{"workspace/note.md": []byte("remote\n")}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorizedImageThreeSyncsAcrossDevicesKeepAsset(t *testing.T) {
	for _, document := range []string{"note.md", "docs/note.md"} {
		t.Run(document, func(t *testing.T) { testAuthorizedImageThreeSyncsAcrossDevicesKeepAsset(t, document) })
	}
}

func testAuthorizedImageThreeSyncsAcrossDevicesKeepAsset(t *testing.T, document string) {
	a, b := syncSafetyModel(t), syncSafetyModel(t)
	for _, state := range []*model{a, b} {
		if err := os.MkdirAll(filepath.Join(state.session.Root, filepath.Dir(document)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	documentKey := "workspace/" + filepath.ToSlash(document)
	external := workspace.CleanResolvedPath(t.TempDir())
	asset := filepath.Join(external, "photo.png")
	picture := imagePNG(t, 2, 2)
	if err := os.WriteFile(asset, picture, 0600); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Join(a.session.Root, filepath.Dir(document)), asset)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("original\n![photo](<" + filepath.ToSlash(rel) + ">)\n")
	if err := os.WriteFile(filepath.Join(a.session.Root, document), raw, 0600); err != nil {
		t.Fatal(err)
	}
	a.imageHost.cfg.Local.AuthorizedRoots = []string{external}
	cfg := syncbackup.Config{SyncWorkspace: true, SyncMediaAndRich: true}
	now := time.Now()
	projected, before, err := a.syncCoord().collectSyncInputs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	first := syncbackup.MergeTrees(nil, projected, nil, false, syncbackup.RemoteTreeMeta{}, "a", "a", now)
	applyMediaSyncResult(t, a, before, &first)
	remote := first.MergedRemote
	downloaded := syncbackup.MergeTrees(nil, map[string][]byte{}, remote, true, syncbackup.RemoteTreeMeta{}, "b", "b", now)
	applyMediaSyncResult(t, b, map[string][]byte{}, &downloaded)
	body := append([]byte("changed on device B\n"), remote[documentKey]...)
	if err := os.WriteFile(filepath.Join(b.session.Root, document), body, 0600); err != nil {
		t.Fatal(err)
	}
	bFiles, bBefore, err := b.syncCoord().collectSyncInputs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pushed := syncbackup.MergeTrees(downloaded.NextBaseline, bFiles, remote, true, syncbackup.RemoteTreeMeta{}, "b", "b", now)
	applyMediaSyncResult(t, b, bBefore, &pushed)
	aFiles, aBefore, err := a.syncCoord().collectSyncInputs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	second := syncbackup.MergeTrees(first.NextBaseline, aFiles, pushed.MergedRemote, true, syncbackup.RemoteTreeMeta{}, "a", "a", now)
	applyMediaSyncResult(t, a, aBefore, &second)
	refs := markdownmedia.ImageReferences(body)
	if len(refs) != 1 {
		t.Fatal("bad fixture")
	}
	doc, err := a.session.Open(filepath.Join(a.session.Root, document))
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := readDocumentOrVaultAssetWithPath(a, doc, refs[0].Destination); err != nil || !bytes.Equal(got, picture) {
		t.Fatalf("device A image lost after remote edit: %v", err)
	}
	thirdFiles, thirdBefore, err := a.syncCoord().collectSyncInputs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	third := syncbackup.MergeTrees(second.NextBaseline, thirdFiles, second.MergedRemote, true, syncbackup.RemoteTreeMeta{}, "a", "a", now)
	applyMediaSyncResult(t, a, thirdBefore, &third)
	key := "workspace/" + filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(document), filepath.FromSlash(refs[0].Destination))))
	if !bytes.Equal(third.MergedRemote[key], picture) || third.Tombstones[key] != "" {
		t.Fatal("third sync deleted remote asset")
	}
}

func applyMediaSyncResult(t *testing.T, state *model, before map[string][]byte, merged *syncbackup.MergeResult) {
	t.Helper()
	key := syncOperationKey(state)
	state.sync.scan.start(state.invalidator.Invalidate, func(context.Context) (syncOpResult, error) {
		return syncOpResult{key: key, local: before, merged: merged}, nil
	})
	for i := 0; i < 10000 && state.sync.busy(); i++ {
		state.syncCoord().drainSync()
		runtime.Gosched()
	}
	if state.sync.busy() {
		t.Fatal("sync result was not drained")
	}
	if strings.Contains(state.sync.feedback, "失败") || strings.Contains(state.sync.feedback, "conflict") {
		t.Fatal(state.sync.feedback)
	}
}

func TestInvalidAuthorizedImagesDoNotAbortBackup(t *testing.T) {
	for _, kind := range []string{"corrupt", "unsupported", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			state := syncSafetyModel(t)
			external := workspace.CleanResolvedPath(t.TempDir())
			asset := filepath.Join(external, "photo.png")
			if err := os.WriteFile(asset, []byte("not an image"), 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "oversized" {
				if err := os.Truncate(asset, syncbackup.MaxSyncAssetFileBytes+1); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "unsupported" {
				if err := os.WriteFile(asset, []byte(`<svg width="16" height="16"><filter/></svg>`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			relative, err := filepath.Rel(state.session.Root, asset)
			if err != nil {
				t.Fatal(err)
			}
			raw := []byte("![photo](<" + filepath.ToSlash(relative) + ">)\n")
			if err := os.WriteFile(filepath.Join(state.session.Root, "note.md"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			state.imageHost.cfg.Local.AuthorizedRoots = []string{external}
			files, err := state.syncCoord().collectBackupFiles(syncbackup.Config{SyncWorkspace: true, SyncMediaAndRich: true})
			if err != nil {
				t.Fatalf("one unusable image aborted whole backup: %v", err)
			}
			if !bytes.Equal(files["workspace/note.md"], raw) {
				t.Fatal("invalid image rewrote source")
			}
		})
	}
}
