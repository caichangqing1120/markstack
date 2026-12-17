package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRecentPreviewBoundedChinese(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "年报.md")
	if err := os.WriteFile(file, []byte(strings.Repeat("中", 5000)), 0600); err != nil {
		t.Fatal(err)
	}
	body, when, err := RecentPreview(file)
	if err != nil || len(body) != 8190 || when.IsZero() || !utf8.ValidString(body) || strings.Trim(body, "中") != "" {
		t.Fatalf("bounded UTF-8 prefix len=%d at %v err=%v", len(body), when, err)
	}
	if _, _, err := RecentPreview(filepath.Join(dir, "unknown.bin")); err == nil {
		t.Fatal("opened unsupported file")
	}
}

func TestRecentPreviewRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	file := filepath.Join(other, "private.md")
	if err := os.WriteFile(file, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(file, link); err != nil {
		t.Skip(err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{link, filepath.Join(alias, "private.md")} {
		if text, _, err := RecentPreview(p); err == nil || text != "" {
			t.Fatalf("read symlink %q", p)
		}
	}
}
