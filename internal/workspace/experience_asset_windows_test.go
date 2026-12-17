package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExperienceHiddenImagesRejectJunction(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	doc := filepath.Join(dir, "note.md")
	if err := os.WriteFile(doc, nil, 0600); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(outside, "a.png")
	if err := os.WriteFile(image, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	location, err := CanonicalLocation(doc)
	if err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(dir, ".imgs")
	if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junction, outside).CombinedOutput(); err != nil {
		t.Skipf("junction unavailable: %v %s", err, out)
	}
	if _, err := ReadAsset(dir, doc, location, ".imgs/a.png"); err == nil {
		t.Fatal("junction accepted for read")
	}
	if _, err := WriteImportedAsset(doc, location, "", ".imgs", "b.png", nil); err == nil {
		t.Fatal("junction accepted for write")
	}
}
