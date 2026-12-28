package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/workspace"
)

// Exercise the same event and disk paths as an editing session, including
// palette selection, a file-tree context menu and both save targets.
func TestReferenceKeyboardAndFileRoundTrip(t *testing.T) {
	s, hs, d, _ := openV05HeadlessSession(t, 1340, 800)
	root := workspace.CleanResolvedPath(t.TempDir())
	a := filepath.Join(root, "习题.md")
	b := filepath.Join(root, "参考答案.md")
	primary := "\xef\xbb\xbf# 习题\r\n\r\n我的思路\r\n\r\n" + strings.Repeat("独立阅读的正文。\r\n\r\n", 36) + "## 第十八题解析\r\n\r\n" + strings.Repeat("解答步骤。\r\n\r\n", 36)
	secondary := "# 参考答案\n\n未修改部分 **严格保留**\n\n" + strings.Repeat("第二篇正文。\n\n", 42)
	for path, data := range map[string]string{a: primary, b: secondary} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	settle := func() { t.Helper(); check(d.Pump()); check(hs.Rest()) }
	chord := func(mod gfx.Modifiers, key rune) {
		t.Helper()
		_, err := d.ShortcutChord(mod, key)
		check(err)
		settle()
	}
	verify := func(path, want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		check(err)
		if !bytes.Equal(data, []byte(want)) {
			t.Fatalf("unexpected change in %s: %d bytes, want %d, start %.65q", filepath.Base(path), len(data), len(want), string(data))
		}
	}
	m5OpenWorkspace(t, d, root)
	m5OpenFile(t, d, a)
	clickID(t, d, renderedModeID)
	settle()
	first := s.session.Current()
	if first.Path != a || !first.HasBOM() || first.Newline() != "\r\n" {
		t.Fatalf("initial file: %s", first.Path)
	}
	rp := &s.panels.refPane
	chord(primaryModifier()|gfx.ModifierAlt, 'p')
	if !rp.open || rp.Document != first {
		t.Fatal("toggle did not open a second view of the same document")
	}
	original := s.previewScroll
	check(d.Scroll(gfx.ScrollEvent{X: rp.left + 10, Y: rp.bodyRect.Y + 90, Precise: true, DeltaY: 240}))
	settle()
	saved := rp.scroll
	if saved < 100 || s.previewScroll != original {
		t.Fatal("scroll did not stay local")
	}
	chord(primaryModifier()|gfx.ModifierAlt, 'p')
	chord(primaryModifier()|gfx.ModifierAlt, 'p')
	if !rp.open || rp.scroll < saved-2 || rp.scroll > saved+2 {
		t.Fatalf("collapsed position %.1f -> %.1f", saved, rp.scroll)
	}
	chord(primaryModifier()|gfx.ModifierShift, 'p')
	check(d.Type("#第十八题解析"))
	settle()
	if s.palette.query == nil || len(s.palette.results) != 1 {
		t.Fatalf("heading search got %d results", len(s.palette.results))
	}
	check(d.Key(gfx.KeyEnter, gfx.ModifierAlt))
	settle()
	if rp.scroll < 900 || s.session.Current() != first || s.previewScroll != original {
		t.Fatalf("jump moved wrong pane: primary %v, reference %v", s.previewScroll, rp.scroll)
	}
	clickID(t, d, refPaneOpenTabID)
	settle()
	if !s.rich.active || s.rich.input.String() != "第十八题解析" {
		t.Fatalf("expected heading editor after handoff, got %v", s.rich.active)
	}
	check(d.Type("已核对"))
	settle()
	if !strings.Contains(rp.Source, "第十八题解析已核对") {
		t.Fatal("uncommitted working copy not visible in other pane")
	}
	verify(a, primary)
	chord(primaryModifier(), 's')
	primary = strings.Replace(primary, "第十八题解析", "第十八题解析已核对", 1)
	verify(a, primary)
	verify(b, secondary)
	clickID(t, d, refPaneOpenTabID)
	settle()
	if s.session.Current() != first {
		t.Fatal("duplicate tab for the same document")
	}
	var fileRow gfx.ID
	for _, hit := range d.Snapshot().Hits {
		if _, ok := hit.ID.In(fileRows); ok && (hit.Label == "参考答案.md" || hit.Hint == b) {
			fileRow = hit.ID
			break
		}
	}
	if fileRow.IsZero() {
		t.Fatal("answer file not found in sidebar")
	}
	rightClickID(t, d, fileRow)
	clickID(t, d, refPaneMenuID)
	settle()
	if rp.Path != b || s.session.Current() != first || rp.Source != secondary {
		t.Fatalf("failed to open second file alongside: %q %q", rp.Path, s.message)
	}
	clickID(t, d, refPaneOpenTabID)
	settle()
	if s.session.Current().Path != b || rp.Document != first || !s.rich.active {
		t.Fatal("file handoff failed")
	}
	check(d.Type("已复核"))
	settle()
	verify(a, primary)
	verify(b, secondary)
	chord(primaryModifier(), 's')
	secondary = strings.Replace(secondary, "参考答案", "参考答案已复核", 1)
	verify(a, primary)
	verify(b, secondary)
	for path, want := range map[string]string{a: primary, b: secondary} {
		snap, err := workspace.Load(path)
		check(err)
		if snap.Text != strings.TrimPrefix(want, "\ufeff") {
			t.Fatalf("reload mismatch: %s", filepath.Base(path))
		}
	}
	t.Logf("round trip: %d bytes BOM+CRLF, %d bytes LF, both verified", len(primary), len(secondary))
}
