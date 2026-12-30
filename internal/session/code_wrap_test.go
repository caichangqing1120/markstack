package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeWrapSaveReopenAndIdentity(t *testing.T) {
	dir := t.TempDir()
	store := &PreferencesStore{Path: filepath.Join(dir, "private", "preferences.json")}
	file := filepath.Join(dir, "文档.md")
	other := filepath.Join(dir, "副本.md")
	const code = "~~~go\r\nprintln(1)\r\n~~~\r\n"
	raw := "开头\r\n\r\n" + code + "\r\n" + code
	write := func(path, source string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("\xef\xbb\xbf"+source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(file, raw)
	open := func(s *Session, path string) *Document {
		t.Helper()
		d, err := s.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	s := New()
	doc := open(s, file)
	first := strings.Index(raw, "~~~go")
	last := strings.LastIndex(raw, "~~~go")
	doc.ToggleCodeWrap(store, first, true)
	if doc.Dirty() || doc.CodeWrap(store, first, true) || !doc.CodeWrap(store, last, true) {
		t.Fatal("view preference changed document or another fence")
	}
	if err := doc.EditRange(0, 0, "新"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(s.Active, ""); err != nil {
		t.Fatal(err)
	}
	first += len("新")
	last += len("新")
	write(other, "新"+raw)
	s = New()
	doc = open(s, file)
	if doc.CodeWrap(store, first, true) || !doc.CodeWrap(store, last, true) || !open(s, other).CodeWrap(store, first, true) {
		t.Fatal("positions on reopen or document isolation")
	}
	if err := doc.EditRange(first, last, ""); err != nil {
		t.Fatal(err)
	}
	if !doc.CodeWrap(store, first, true) {
		t.Fatal("deleted fence passed option to next fence")
	}
	write(file, "改"+raw)
	if !open(New(), file).CodeWrap(store, first, true) {
		t.Fatal("external replacement reused stale options")
	}
}
func TestCodeWrapJournalUnavailable(t *testing.T) {
	d := New().Current()
	d.Replace("~~~\nx\n~~~")
	d.ToggleCodeWrap(nil, 0, true)
	d.fences.revision = ^uint64(0)
	if !d.CodeWrap(nil, 0, true) {
		t.Fatal("unavailable edit log must invalidate positions")
	}
}
