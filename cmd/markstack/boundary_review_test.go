package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"

	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/markdownmedia"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestBoundaryTargetProjection(t *testing.T) {
	for _, mode := range []string{"restore", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			owner := syncSafetyModel(t)
			path := filepath.Join(owner.session.Root, "source.md")
			if err := os.WriteFile(path, []byte("Local text"), 0600); err != nil {
				t.Fatal(err)
			}
			peer := newDetachedWindowModel(owner)
			t.Cleanup(peer.shutdownBackground)
			peer.session.Root = owner.session.Root
			doc, err := peer.session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			peer.rich = renderedEditor{active: true, documentID: doc.ID, source: doc.Text(), input: text.NewEditor("Committed projected draft")}
			if !peer.hasCommittedProjectionFor(doc) || doc.Dirty() || peer.documentComposing(doc) {
				t.Fatal("invalid fixture")
			}
			if mode == "restore" {
				err = owner.syncCoord().applyWorkspaceRestore(map[string][]byte{"workspace/source.md": []byte("Remote")}, &workspaceJournal{})
			} else {
				owner.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/source.md", WorkspaceRel: "source.md", ConflictRel: "source-copy.md", RemoteBytes: []byte("Remote")}}
				owner.syncCoord().resolveConflict(0, "accept-remote")
			}
			raw, _ := os.ReadFile(path)
			if string(raw) != "Local text" || !peer.hasCommittedProjectionFor(doc) {
				t.Fatalf("lost target projected draft: disk=%q projection=%v err=%v", raw, peer.hasCommittedProjectionFor(doc), err)
			}
		})
	}
}
func TestBoundaryPublishAlias(t *testing.T) {
	s := syncSafetyModel(t)
	path := filepath.Join(s.session.Root, "source.md")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := s.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	file := "a%20b.gif"
	data := []byte("GIF89a")
	if err = os.WriteFile(filepath.Join(s.session.Root, file), data, 0600); err != nil {
		t.Fatal(err)
	}
	projected, load, err := prepareExportMedia(s, doc, []byte("![pic](<"+file+">)"))
	if err != nil {
		t.Fatal(err)
	}
	opts := exporthtml.PublishOptions{Preset: exporthtml.PublishWeChat, LoadImage: load}
	t.Run("pending", func(t *testing.T) {
		out, err := exporthtml.RenderPublishHTML(projected, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("pending=%q, html=%s", out.LocalImagesPending, out.HTML)
		if len(out.LocalImagesPending) != 1 || out.LocalImagesPending[0] != file || strings.Contains(out.HTML, "__markstack_media__") {
			t.Fatalf("pending=%q; synthetic src in clipboard", out.LocalImagesPending)
		}
	})
	t.Run("upload", func(t *testing.T) {
		opts.UploadImage = func(name string, raw []byte) (string, error) {
			if !bytes.Equal(raw, data) {
				return "", errors.New("wrong bytes")
			}
			mime := markdownmedia.ImageMimeForExt(filepath.Ext(name))
			if mime != "image/gif" {
				t.Errorf("%q MIME %q", name, mime)
			}
			return "https://example.invalid/image.gif", nil
		}
		out, err := exporthtml.RenderPublishHTML(projected, opts)
		if err != nil || out.UploadedCount != 1 {
			t.Fatalf("%v %d", err, out.UploadedCount)
		}
	})
}
func TestBoundaryPendingPeer(t *testing.T) {
	for _, mode := range []string{"restore", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			s := syncSafetyModel(t)
			path := filepath.Join(s.session.Root, "source.md")
			if err := os.WriteFile(path, []byte("Local"), 0600); err != nil {
				t.Fatal(err)
			}
			peer := newDetachedWindowModel(s)
			t.Cleanup(peer.shutdownBackground)
			peer.session.Root = s.session.Root
			doc, err := peer.session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			other := peer.session.NewDocument()
			other.Replace("editing")
			peer.session.RequestClose(peer.session.Active)
			if peer.session.Pending() == nil {
				t.Fatal("missing fixture confirmation")
			}
			remote, err := workspace.EncodeText("Remote", workspace.EncodingUTF16LE, true)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "restore" {
				if err := s.syncCoord().applyWorkspaceRestore(map[string][]byte{"workspace/source.md": remote}, &workspaceJournal{}); !errors.Is(err, workspace.ErrConflict) {
					t.Fatalf("pending window restore error: %v", err)
				}
			} else {
				s.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/source.md", WorkspaceRel: "source.md", ConflictRel: "source-copy.md", RemoteBytes: remote}}
				s.syncCoord().resolveConflict(0, "accept-remote")
				if len(s.sync.conflicts) != 1 {
					t.Fatal("conflict cleared while another window needs confirmation")
				}
			}
			disk, _ := os.ReadFile(path)
			if string(disk) != "Local" || doc.Text() != "Local" || peer.session.Pending() == nil {
				t.Fatalf("pending window changed: disk=%q peer=%q, message %q", disk, doc.Text(), s.message)
			}
		})
	}
}

func TestBoundaryEscapedURICompat(t *testing.T) {
	s := syncSafetyModel(t)
	path := filepath.Join(s.session.Root, "note.md")
	os.WriteFile(path, nil, 0600)
	doc, err := s.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.session.Root, "a b.png"), imagePNG(t, 2, 2), 0600); err != nil {
		t.Fatal(err)
	}
	src := []byte("![pic](a%20b.png)")
	projected, load, err := prepareExportMedia(s, doc, src)
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		key  string
		data []byte
	}{{"pre-change", src}, {"candidate", projected}} {
		output, err := exportdocx.RenderMarkdown(sample.data, load)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, f := range z.File {
			if strings.HasPrefix(f.Name, "word/media/") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s media=%d", sample.key, n)
		}
	}
}
func TestBoundaryMHBudget(t *testing.T) {
	s := syncSafetyModel(t)
	ext := workspace.CleanResolvedPath(t.TempDir())
	s.imageHost.cfg.Local.AuthorizedRoots = []string{ext}
	file := filepath.Join(ext, "picture.png")
	data := imagePNG(t, 2, 2)
	os.WriteFile(file, data, 0600)
	rel, _ := filepath.Rel(s.session.Root, file)
	md := []byte("![img](<" + filepath.ToSlash(rel) + ">)")
	os.WriteFile(filepath.Join(s.session.Root, "note.md"), md, 0600)
	f := map[string][]byte{"workspace/note.md": md}
	// 32 MiB of existing assets including 4-byte .MH. Reuse storage for the size-only images.
	buf := make([]byte, 4<<20)
	for i := 0; i < 8; i++ {
		f[fmt.Sprintf("workspace/%d.png", i)] = buf
	}
	f["workspace/0.png"] = buf[:len(buf)-len(data)-1]
	mh := bytes.Repeat([]byte{' '}, len(data)+1)
	os.WriteFile(filepath.Join(s.session.Root, "note.MH"), mh, 0600)
	f["workspace/note.MH"] = mh
	if err := collectAuthorizedImageAssets(s, f); err == nil {
		t.Fatalf("archived %d bytes past 32MiB media cap", len(data))
	}
}
func TestBoundaryOtherMarkdownConflict(t *testing.T) {
	for _, ext := range []string{".md", ".markdown", ".mdx", ".mdown", ".mh", ".MD", ".MARKDOWN", ".MDX", ".MDOWN", ".MH"} {
		t.Run(ext, func(t *testing.T) {
			key := "workspace/note" + ext
			base := map[string]string{key: syncbackup.ContentHash([]byte("Original"))}
			r := syncbackup.MergeTrees(base, map[string][]byte{key: []byte("Local")}, map[string][]byte{key: []byte("Remote")}, true, syncbackup.RemoteTreeMeta{}, "local", "local", time.Unix(100, 0))
			if len(r.Conflicts) == 0 {
				t.Fatalf("lost remote Markdown: merged=%q entries=%d", r.MergedRemote[key], len(r.MergedRemote))
			}
		})
	}
}
func TestBoundaryCrossEncodingStaleConflict(t *testing.T) {
	s := syncSafetyModel(t)
	path := filepath.Join(s.session.Root, "note.md")
	local := []byte("Original")
	if err := os.WriteFile(path, local, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := s.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := workspace.EncodeText("Remote", workspace.EncodingUTF16LE, true)
	if err != nil {
		t.Fatal(err)
	}
	s.sync.conflicts = []syncbackup.ConflictRecord{{ArchivePath: "workspace/note.md", WorkspaceRel: "note.md", ConflictRel: "note-copy.md", LocalBytes: local, RemoteBytes: remote}}
	external := []byte("new external edits after conflict")
	if err = os.WriteFile(path, external, 0600); err != nil {
		t.Fatal(err)
	}
	s.syncCoord().resolveConflict(0, "accept-remote")
	raw, _ := os.ReadFile(path)
	if !bytes.Equal(raw, external) {
		t.Fatalf("external edits overwritten; conflict count=%d", len(s.sync.conflicts))
	}
}

func TestBoundaryConflictDiffDecodesSourceEncoding(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF16LE, workspace.EncodingUTF16BE, workspace.EncodingGB18030} {
		raw, err := workspace.EncodeText("中文\r\n", kind, kind == workspace.EncodingUTF16LE || kind == workspace.EncodingUTF16BE)
		if err != nil {
			t.Fatal(err)
		}
		if got := syncConflictText(raw); got != "中文\r\n" {
			t.Fatalf("diff got %q for %s", got, kind)
		}
	}
}
