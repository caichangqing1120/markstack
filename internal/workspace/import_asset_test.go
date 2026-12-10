package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalAssetLayoutCollisionAndAuthorizedReads(t *testing.T) {
	dir := t.TempDir()
	document := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(document, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	location, err := CanonicalLocation(document)
	if err != nil {
		t.Fatal(err)
	}
	first, err := WriteImportedAsset(document, location, "", "assets/2026/12", "中文 image.png", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	same, err := WriteImportedAsset(document, location, "", "assets/2026/12", "中文 image.png", []byte("first"))
	if err != nil || same != first {
		t.Fatalf("identical import not reused: %q %v", same, err)
	}
	different, err := WriteImportedAsset(document, location, "", "assets/2026/12", "中文 image.png", []byte("different"))
	if err != nil || different == first {
		t.Fatalf("collision overwritten: %q %v", different, err)
	}
	root := t.TempDir()
	relative, err := WriteImportedAsset(document, location, root, ".", "external.png", []byte("selected root"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAsset("", document, location, relative); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("generic reader gained external permission: %v", err)
	}
	if _, _, err := ReadAuthorizedAsset(document, location, relative, nil); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("missing authorization accepted: %v", err)
	}
	data, _, err := ReadAuthorizedAsset(document, location, relative, []string{root})
	if err != nil || !bytes.Equal(data, []byte("selected root")) {
		t.Fatalf("authorized read: %q %v", data, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(first))); string(got) != "first" {
		t.Fatal("original asset overwritten")
	}
}

func TestLocalAssetLayoutRejectsSymlinksAndUnboundDocument(t *testing.T) {
	dir := t.TempDir()
	document := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(document, nil, 0600); err != nil {
		t.Fatal(err)
	}
	location, _ := CanonicalLocation(document)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "assets")); err != nil {
		t.Skip(err)
	}
	if _, err := WriteImportedAsset(document, location, "", "assets/deep", "x.png", []byte("bytes")); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("symlink directory accepted: %v", err)
	}
	if _, err := WriteImportedAsset(document, location+"-stale", outside, ".", "x.png", nil); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("stale document accepted: %v", err)
	}
	link := filepath.Join(t.TempDir(), "root")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteImportedAsset(document, location, link, ".", "x.png", nil); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("authorized root symlink accepted: %v", err)
	}
}
