package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/markdownmedia"
)

func TestBundleWorkFreezesArticleReferencesBeforeBackgroundRead(t *testing.T) {
	s, _, path, img := imageHostPasteFixture(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "pic.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.session.Current().EditRange(0, 0, "![图](pic.png)"); err != nil {
		t.Fatal(err)
	}
	openDocumentAssets(s)
	a := s.media.manager.documentAssets
	work, err := a.bundleWork(s, filepath.Join(t.TempDir(), "copy.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.refs) != 1 {
		t.Fatalf("unexpected references %v", a.refs)
	}
	// The panel can be rebound while a previously scheduled job runs.
	a.refs[0].Destination = "missing.png"
	a.path = "changed.mh"
	data, err := work(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	target := markdownmedia.LocalImageAssetPath(img, ".png")
	article, err := fs.ReadFile(archive, "article.md")
	if err != nil || !bytes.Contains(article, []byte("![图]("+target+")")) {
		t.Fatalf("article %q: %v", article, err)
	}
	picture, err := fs.ReadFile(archive, target)
	if err != nil || !bytes.Equal(picture, img) {
		t.Fatal("image not bundled", err)
	}
}
