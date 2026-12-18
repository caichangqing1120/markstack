package main

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/markdownmedia"
)

func testImageURI(name string) string {
	p := filepath.ToSlash(name)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func TestImageFileURIBoundaryAndExport(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	dir := filepath.Dir(file)
	local := filepath.Join(dir, "图 1.png")
	other := canonicalTestDir(t)
	outside := filepath.Join(other, "外部.png")
	for _, p := range []string{local, outside} {
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	doc := s.session.Current()
	uri := testImageURI(local)
	ext := testImageURI(outside)
	for _, bad := range []string{ext, "file://example.org/secret.png", strings.Replace(uri, "file:///", "file:////", 1), uri + "?x=1", uri + "#x", strings.Replace(uri, "%20", "%2F", 1), strings.Replace(uri, "%20", "%5C", 1), strings.Replace(uri, "%20", "/%2e%2e/", 1)} {
		if data, _, err := readDocumentOrVaultAssetWithPath(s, doc, bad); err == nil || len(data) > 0 {
			t.Fatalf("accepted %s", bad)
		}
	}
	s.imageHost.cfg.Local.AuthorizedRoots = []string{other}
	for _, dest := range []string{uri, strings.Replace(uri, "file:///", "file://localhost/", 1), ext} {
		b, _, err := readDocumentOrVaultAssetWithPath(s, doc, dest)
		if err != nil || !bytes.Equal(b, picture) {
			t.Errorf("local URI failed %v", err)
			continue
		}
		src := []byte("![图](" + dest + " \"说明\")")
		projected, load, err := prepareExportMedia(s, doc, src)
		if err != nil || bytes.Contains(projected, []byte("file:")) {
			t.Fatalf("not projected: %s %v", projected, err)
		}
		checkAllMediaFormats(t, projected, load, picture)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(dir, "assets", "keep.png")
	if err := os.WriteFile(saved, picture, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ref.md"), []byte("![keep]("+testImageURI(saved)+")"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := markdownmedia.Audit(t.Context(), dir)
	if err != nil || len(report.Referenced) == 0 {
		t.Fatalf("file URI incorrectly marked orphan: %v", err)
	}
}

func TestImageAutoRepairReviewAndUndo(t *testing.T) {
	s, d, file, picture := imageHostPasteFixture(t)
	dir := filepath.Dir(file)
	for _, rel := range []string{"found/图 1.png", "found/ambiguous.png", "second/ambiguous.png", "local.png"} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	uri := testImageURI(filepath.Join(dir, "local.png"))
	original := "开头\r\n![图](old/图%201.png \"题注\")\r\n![再用](old/图%201.png)\r\n![歧义](old/ambiguous.png)\r\n![绝对](" + uri + ")\r\n![在线](https://example.org/remote.png)\r\n\r\n~~~md\r\n![代码](old/图%201.png)\r\n~~~\r\n"
	doc := s.session.Current()
	doc.Replace(original)
	s.mode = editMode
	openDocumentAssets(s)
	s.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, assetControls.At(13))
	a := s.media.manager.documentAssets
	pumpAIUntil(t, d, func() bool { return len(a.changes) > 0 })
	if len(a.changes) != 2 || doc.Text() != original {
		t.Fatalf("unsafe review: %d", len(a.changes))
	}
	clickID(t, d, assetControls.At(4))
	pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
	got := doc.Text()
	if strings.Count(got, "assets/") != 3 || !strings.Contains(got, "题注") || !strings.Contains(got, "old/ambiguous.png") || !strings.Contains(got, "![代码](old/图%201.png)") || !strings.Contains(got, "https://example.org/") || strings.Contains(got, uri) {
		t.Fatal(got)
	}
	if !doc.Editor.Undo() || doc.Text() != original {
		t.Fatal("not one undo unit")
	}
}

func TestImageAutoRepairRevalidatesWholeBatch(t *testing.T) {
	for _, event := range []string{"replacement", "revocation", "duplicate", "restoration", "switch", "conflict", "skip", "cancel"} {
		t.Run(event, func(t *testing.T) {
			s, d, file, picture := imageHostPasteFixture(t)
			dir := filepath.Dir(file)
			other := canonicalTestDir(t)
			put := func(p string, b []byte) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			put(filepath.Join(dir, "images", "a.png"), picture)
			external := filepath.Join(other, "b.png")
			put(external, picture)
			s.imageHost.cfg.Local.AuthorizedRoots = []string{other}
			doc := s.session.Current()
			src := "<img title='内容' src='old/a.png' width='80'>\r\n\r\n![图](old/b.png)\r\n"
			doc.Replace(src)
			s.mode = editMode
			openDocumentAssets(s)
			a := s.media.manager.documentAssets
			if err := a.startImageRepair(s, false); err != nil {
				t.Fatal(err)
			}
			pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
			if len(a.changes) != 2 || a.changes[0].thumbnail.Width < 1 {
				t.Fatal(a.status)
			}
			switch event {
			case "replacement":
				put(external, append(picture, 0))
			case "revocation":
				s.imageHost.cfg.Local.AuthorizedRoots = nil
			case "duplicate":
				put(filepath.Join(dir, "images", "b.png"), picture)
			case "restoration":
				put(filepath.Join(dir, "old", "b.png"), picture)
			case "switch":
				doc.Replace(src + "changed")
				if err := a.apply(s); err == nil || doc.Text() != src+"changed" {
					t.Fatal("accepted stale document")
				}
				return
			case "conflict":
				put(filepath.Join(dir, a.changes[0].target), []byte("other"))
			case "skip":
				clickID(t, d, assetControls.At(3))
				clickID(t, d, assetControls.At(14))
			case "cancel":
				clickID(t, d, assetControls.At(5))
				if doc.Text() != src || len(a.changes) > 0 {
					t.Fatal("cancel mutated document")
				}
				return
			}
			clickID(t, d, assetControls.At(4))
			pumpAIUntil(t, d, func() bool { return a.repairScan.ready == nil })
			if event == "skip" {
				if doc.Text() != strings.Replace(src, "old/a.png", a.changes[0].target, 1) {
					t.Fatal(doc.Text())
				}
				return
			}
			if doc.Text() != src {
				t.Fatal("stale plan written", doc.Text())
			}
			if event == "conflict" {
				data, err := os.ReadFile(filepath.Join(dir, localImageAssetPath(picture, ".png")))
				if err != nil || string(data) != "other" {
					t.Fatal("overwrote collision")
				}
			} else if _, err := os.Stat(filepath.Join(dir, "assets")); !os.IsNotExist(err) {
				t.Fatal("wrote partial batch")
			}
		})
	}
}

func TestImageAutoRepairSkipsSymlinkAndHiddenMatches(t *testing.T) {
	s, _, file, picture := imageHostPasteFixture(t)
	dir := filepath.Dir(file)
	other := canonicalTestDir(t)
	if err := os.MkdirAll(filepath.Join(dir, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, ".ssh", "hidden.png"), filepath.Join(other, "outside.png")} {
		if err := os.WriteFile(p, picture, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(other, filepath.Join(dir, "alias")); err != nil {
		t.Skip(err)
	}
	openDocumentAssets(s)
	access := s.media.manager.documentAssets.currentAccess(s)
	for _, rel := range []string{".ssh/hidden.png", "alias/outside.png"} {
		if _, _, _, err := access.read(testImageURI(filepath.Join(dir, rel))); err == nil {
			t.Fatal("read", rel)
		}
	}
	plan, err := access.imageRepairs(t.Context(), []assetChange{{from: "old/hidden.png"}, {from: "old/outside.png"}}, false)
	if err != nil || len(plan.changes) > 0 {
		t.Fatal("untrusted candidate", err)
	}
}
