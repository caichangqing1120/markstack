package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExperienceHiddenImages(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "稿.md")
	if err := os.WriteFile(doc, nil, 0600); err != nil {
		t.Fatal(err)
	}
	loc, err := CanonicalLocation(doc)
	if err != nil {
		t.Fatal(err)
	}
	link, err := WriteImportedAsset(doc, loc, "", "./.imgs", "中 文.PNG", []byte("photo"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := ReadAsset("", doc, loc, link)
	if err != nil || string(data) != "photo" {
		t.Fatal(link, err)
	}
	if _, err := WriteImportedAsset(doc, loc, "", ".git", "evil.png", nil); err == nil {
		t.Fatal("sensitive directory accepted")
	}
}

func TestExperienceHiddenImagesPathPolicy(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "稿.md")
	if err := os.WriteFile(doc, nil, 0600); err != nil {
		t.Fatal(err)
	}
	loc, err := CanonicalLocation(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{".git", ".Git", ".ssh", ".config", "unsafe/../.imgs", "//server/share", `\\server\share`, ".imgs:stream"} {
		if _, err := WriteImportedAsset(doc, loc, "", folder, "a.png", nil); err == nil {
			t.Errorf("accepted directory %q", folder)
		}
	}
	if _, err := workspaceComponents(filepath.Join(".imgs", "a.png")); err == nil {
		t.Fatal("workspace policy changed")
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "image.png"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	link, err := filepath.Rel(filepath.Dir(loc), filepath.Join(outside, "image.png"))
	if err != nil {
		t.Fatal(err)
	}
	link = filepath.ToSlash(link)
	if _, err := ReadAsset(dir, doc, loc, link); err == nil {
		t.Fatal("crossed root")
	}
	if _, _, err := ReadAuthorizedAsset(doc, loc, link, []string{outside}); err != nil {
		t.Fatal("explicit grant", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, ".imgs")); err != nil {
		t.Skip(err)
	}
	if _, err := ReadAsset(dir, doc, loc, ".imgs/image.png"); err == nil {
		t.Fatal("read through link")
	}
	if _, err := WriteImportedAsset(doc, loc, "", ".imgs", "new.png", nil); err == nil {
		t.Fatal("wrote through link")
	}
}
