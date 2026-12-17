package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExperienceHiddenImagesDarwinSystemAlias(t *testing.T) {
	parent, err := os.MkdirTemp("/tmp", "markstack-images-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(parent) })
	document := filepath.Join(parent, "稿件.md")
	if err := os.WriteFile(document, nil, 0600); err != nil {
		t.Fatal(err)
	}
	location, err := CanonicalLocation(document)
	if err != nil {
		t.Fatal(err)
	}
	grant := filepath.Join(parent, "外部相册")
	if err := os.Mkdir(grant, 0700); err != nil {
		t.Fatal(err)
	}
	link, err := WriteImportedAsset(document, location, grant, ".imgs", "梅花.png", []byte("image"))
	if err != nil || strings.HasPrefix(link, "../") {
		t.Fatalf("alias changed the relative path %q: %v", link, err)
	}
	data, _, err := ReadAuthorizedAsset(document, location, link, []string{grant})
	if err != nil || string(data) != "image" {
		t.Fatalf("granted alias unreadable %q: %v", link, err)
	}
}
