package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHoverPreviewPrefersAnEmptyOpenNoteOverSavedText(t *testing.T) {
	dir := canonicalTestDir(t)
	for _, name := range []string{"a.md", "b.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# saved text\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := newModel()
	defer s.shutdownBackground()
	s.session.Root = dir
	b, err := s.session.Open(filepath.Join(dir, "b.md"))
	if err != nil {
		t.Fatal(err)
	}
	b.Replace("")
	if _, err := s.session.Open(filepath.Join(dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	_, body, _, ok := s.session.LinkPreview("b.md", s.effectiveLocale())
	if !ok || body == "" || strings.Contains(body, "saved text") {
		t.Fatalf("open note hidden by stale disk contents: %q", body)
	}
	if _, text, ok := s.session.TransclusionCard(s.session.Current().Path, "b", ""); !ok || text != "" {
		t.Fatal(text, ok)
	}
}
func TestPaletteHeadingsRefreshWhenOutlineIsHidden(t *testing.T) {
	s := newModel()
	defer s.shutdownBackground()
	current := s.session.Current()
	current.ResetCleanContent("headings.md", "# Old\n")
	if a := s.paletteCtrl().headingEntries(); len(a) != 1 || a[0].zh != "Old" {
		t.Fatal(a)
	}
	current.Replace("# New\r\n\r\n## Next\r\n")
	if a := s.paletteCtrl().headingEntries(); len(a) != 2 || a[0].zh != "New" || a[1].shortcut != "L3" {
		t.Fatalf("stale headings %+v", a)
	}
}
