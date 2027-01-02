package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
	"markstack/internal/workspace"
)

func TestPinyinPaletteRanksLiteralBeforePronunciation(t *testing.T) {
	p := commandPalette{entries: []paletteEntry{
		{zh: "北京", en: "北京"},
		{zh: "BJ.md", en: "BJ.md"},
		{zh: "北京会议", en: "Beijing meeting"},
		{zh: "重庆", en: "Chongqing"},
		{zh: "系统选项", en: "Preferences", aliases: "首选项"},
		{zh: "abc.md", detail: "工作计划/abc.md"},
	}}
	for _, tc := range []struct {
		q    string
		want []int
	}{
		{"bj", []int{1, 2, 0}}, {"BEI JING", []int{2, 0}}, {"cq", []int{3}}, {"zq", []int{3}}, {"sxX", []int{4}}, {"gzjh", []int{5}},
		{"北京", []int{0, 2}}, {"", []int{0, 1, 2, 3, 4, 5}}, {"b.", []int{1, 5}},
	} {
		p.filterQuery(tc.q)
		if !slices.Equal(p.results, tc.want) {
			t.Errorf("query %q got %v want %v", tc.q, p.results, tc.want)
		}
	}
}

func TestPinyinNavigationPreservesTreeAndOutlineIdentity(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "notes/需求文档.md", "# intro\n\n## 工作计划\n\nBody\n")
	m5File(t, root, "other.md", "unchanged")
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	m5OpenWorkspace(t, d, root)
	requireTreeRows(t, s, "XQWD", "notes", "需求文档.md")
	requireTreeRows(t, s, "xuqiuwendang", "notes", "需求文档.md")
	requireTreeRows(t, s, "", "notes", "other.md")
	s.paletteCtrl().open(true, gfx.ID{})
	s.palette.query = text.NewEditor("@xqwd")
	s.paletteCtrl().filter()
	if len(s.palette.results) != 1 || s.palette.entries[s.palette.results[0]].zh != "需求文档.md" {
		t.Fatalf("files %v", s.palette.results)
	}
	s.palette.entries[s.palette.results[0]].run()
	s.palette.query = text.NewEditor("#GZJH")
	s.paletteCtrl().filter()
	if len(s.palette.results) != 1 || s.palette.entries[s.palette.results[0]].zh != "工作计划" {
		t.Fatalf("headings %v", s.palette.results)
	}
	s.palette = commandPalette{}
	s.panes.Outline = true
	s.outlinePanel.filter = text.NewEditor("gzjh")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.outlinePanel.Rows, []int{1}) || s.session.Current().Dirty() {
		t.Fatalf("outline rows=%v dirty=%v", s.outlinePanel.Rows, s.session.Current().Dirty())
	}
}

func TestPinyinSettingsAndRecent(t *testing.T) {
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	if !shortcutMatchesQuery(s, keybindings.FileOpen, "dkwj") || shortcutMatchesQuery(s, keybindings.FileOpen, "ctrl+b") {
		t.Fatal("shortcut label or chord filtering")
	}
	root := canonicalTestDir(t)
	m5File(t, root, "北京.md", "unchanged")
	s.persistence.recents.Files = []string{filepath.Join(root, "other.md"), filepath.Join(root, "北京.md")}
	s.openRecentPanel()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, recentSearchID)
	if err := d.Type("beijing"); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(d, recentRows.At(0)); ok {
		t.Fatal("unmatched recent path visible")
	}
	if _, ok := findHitBounds(d, recentRows.At(1)); !ok {
		t.Fatal("no pinyin match for recent document")
	}
	clickID(t, d, recentCloseID)
	s.openSettingsSection(settingsGeneral)
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, settingsSearchID)
	if err := d.Type("zdbc"); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, settingsSearchHits.At(0))
	if s.settings.section != settingsWriting {
		t.Fatalf("auto-save search opened %v", s.settings.section)
	}
}

func TestPinyinTagFilterUsesOriginalIndex(t *testing.T) {
	root := canonicalTestDir(t)
	m5File(t, root, "notes.md", "Tags #example #需求文档\n")
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	if err := d.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	m5OpenWorkspace(t, d, root)
	m5OpenFile(t, d, filepath.Join(root, "notes.md"))
	clickID(t, d, outlineToggleID)
	clickID(t, d, tagsTabID)
	for deadline := time.Now().Add(3 * time.Second); len(s.tags.data.tags) != 2 && time.Now().Before(deadline); {
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond * 10)
	}
	if len(s.tags.data.tags) != 2 || s.tags.data.tags[1].Name != "需求文档" {
		t.Fatalf("tags %v", s.tags.data.tags)
	}
	clickID(t, d, tagsFilterID)
	if err := d.Type("xqwd"); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(d, tagRows.At(0)); ok {
		t.Fatal("unmatched tag still visible")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(d, tagRows.At(0)); !ok {
		t.Fatal("Escape did not restore tags")
	}
	if err := d.Type("#xuqiuwendang"); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(d, tagRows.At(0)); ok {
		t.Fatal("unmatched tag visible with prefixed query")
	}
	clickID(t, d, tagRows.At(1))
	if s.tags.activeTag != "需求文档" || s.session.Current().Dirty() {
		t.Fatalf("tag %q dirty %v", s.tags.activeTag, s.session.Current().Dirty())
	}
}

func TestPinyinFiltersKeepUndoInField(t *testing.T) {
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	s.mode = renderedMode
	s.session.Current().Replace("unchanged")
	for _, field := range []gfx.ID{tagsFilterID, outlineFilterID, recentSearchID, paletteInputID, settingsSearchID, shortcutSearchID} {
		result := s.onRenderedDocumentHistoryShortcut(gfx.KeyEvent{Target: field, Modifiers: primaryModifier(), Text: "z"})
		if result.Handled || s.session.Current().Text() != "unchanged" {
			t.Errorf("filter %v routed undo to document", field)
		}
	}
}
