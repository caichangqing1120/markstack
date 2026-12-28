package main

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

func TestReferenceContextFilesAndUnnamedTabs(t *testing.T) {
	s, d := testDriver(t)
	dir := workspace.CleanResolvedPath(t.TempDir())
	path := filepath.Join(dir, "answers.md")
	if err := os.WriteFile(path, []byte("答案"), 0600); err != nil {
		t.Fatal(err)
	}
	m5OpenWorkspace(t, d, dir)
	a := s.session.Current()
	if a == nil {
		a = s.session.NewDocument()
	}
	a.Replace("题目")
	b := s.session.NewDocument()
	b.Replace("未保存的另一个文件")
	s.selectDocumentTab(0)
	current := s.session.Current()
	rp := &s.panels.refPane
	for _, tc := range []struct {
		menu fileContextMenuState
		want string
	}{
		{fileContextMenuState{kind: fileContextTreeNode, path: path}, "答案"},
		{fileContextMenuState{kind: fileContextTab, tabIndex: len(s.session.Tabs) - 1}, b.Text()},
	} {
		s.tree.itemMenu = tc.menu
		found := false
		for _, e := range buildFileContextEntries(s) {
			if !e.separator && e.option.ID == refPaneMenuID {
				found = true
				e.action()
				break
			}
		}
		if !found || !rp.open || rp.Source != tc.want || s.session.Current() != current {
			t.Fatalf("menu %v: action=%v ref=%q want=%q", tc.menu.kind, found, rp.Source, tc.want)
		}
	}
}

func TestReferencePaletteAndOutlineJumpToOffset(t *testing.T) {
	s, d := testDriver(t)
	s.mode = readMode
	s.panes.Sidebar = false
	s.panes.Outline = true
	s.panes.RightPane = "outline"
	doc := s.session.Current()
	doc.Replace(referenceChapters())
	referenceFrame(t, d, 1380, 760)
	clickID(t, d, refOutlineButtons.At(2))
	rp := &s.panels.refPane
	if !rp.open || rp.position().Byte != strings.Index(doc.Text(), "## 第 3 题") {
		t.Fatalf("outline jump %+v", rp.position())
	}
	s.closeReferencePane()
	s.paletteCtrl().open(false, gfx.ID{})
	s.palette.query = text.NewEditor("#第 62 题")
	s.paletteCtrl().filter()
	got := s.paletteCtrl().onKey(gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt})
	referenceFrame(t, d, 1380, 762)
	if !got.Handled || !rp.open || s.palette.query != nil || rp.position().Byte != strings.Index(doc.Text(), "## 第 62 题") || s.previewScroll > 1 {
		t.Fatalf("wrong palette jump %v at %+v, main %.1f", got.Handled, rp.position(), s.previewScroll)
	}
}

func TestReferenceWorkspaceMatchesUseRevision(t *testing.T) {
	s, d := testDriver(t)
	root := workspace.CleanResolvedPath(t.TempDir())
	path := filepath.Join(root, "答案.md")
	words := referenceChapters()
	data := []byte("\xef\xbb\xbf" + words)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	m5OpenWorkspace(t, d, root)
	main := s.session.Current()
	if main == nil {
		main = s.session.NewDocument()
		s.resetDocumentView()
	}
	s.mode = readMode
	hit := workspace.SearchHit{Path: path, ByteOffset: strings.Index(words, "## 第 45 题"), MatchBytes: 2, Fingerprint: sha256.Sum256(data)}
	if !s.referenceWorkspaceResult(hit) {
		t.Fatal(s.message)
	}
	referenceFrame(t, d, 1350, 840)
	rp := &s.panels.refPane
	if s.session.Current() != main || rp.position().Byte != hit.ByteOffset {
		t.Fatalf("got %+v want %d", rp.position(), hit.ByteOffset)
	}
	if err := os.WriteFile(path, []byte("new data"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.referenceWorkspaceResult(hit) || rp.Source != words {
		t.Fatal("stale result stole reference")
	}
	second, err := s.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	second.Replace("未落盘的命中")
	s.selectDocumentTab(0)
	hit.FromBuffer = true
	hit.ByteOffset = 0
	hit.MatchBytes = 3
	hit.Fingerprint = sha256.Sum256([]byte(second.CommittedText()))
	if !s.referenceWorkspaceResult(hit) || rp.Source != second.Text() {
		t.Fatal("in-memory match ignored")
	}
	hit.ByteOffset = 1
	if s.referenceWorkspaceResult(hit) {
		t.Fatal("invalid boundary")
	}
	hit.ByteOffset = 0
	hit.MatchBytes = -1
	if s.referenceWorkspaceResult(hit) {
		t.Fatal("negative range")
	}
	hit.MatchBytes = 3
	second.Replace("过期")
	if s.referenceWorkspaceResult(hit) {
		t.Fatal("stale buffer hit")
	}
}

func TestReferenceLinkTargetStaysLocal(t *testing.T) {
	s, d := testDriver(t)
	dir := workspace.CleanResolvedPath(t.TempDir())
	notes, answers := filepath.Join(dir, "notes.md"), filepath.Join(dir, "answers.md")
	body := referenceChapters() + "\n## Solutions\n\nStep by step"
	for _, path := range []string{notes, answers} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !s.openFile(notes) {
		t.Fatal(s.message)
	}
	s.mode = readMode
	main := s.session.Current()
	for _, link := range []string{"#solutions", "answers.md#solutions", workspace.WikiLinkDestination("answers", "Solutions")} {
		if !s.referenceLink(link) {
			t.Fatalf("link %s: %s", link, s.message)
		}
		referenceFrame(t, d, 1290, 740)
		rp := &s.panels.refPane
		if rp.scroll < 2500 || s.session.Current() != main {
			t.Fatal("link did not stay on the right")
		}
	}
	for _, link := range []string{"other.md#missing", "answers.md#missing", "../elsewhere.md", "https://example.com"} {
		if s.referenceLink(link) {
			t.Errorf("accepted %s", link)
		}
	}
}

func TestReferenceFindRestoresStartingPlace(t *testing.T) {
	s, d := testDriver(t)
	s.mode = readMode
	doc := s.session.Current()
	doc.Replace(referenceChapters())
	referenceFrame(t, d, 1280, 740)
	s.previewScroll = 425
	before := s.currentReferenceAnchor()
	openDocumentFind(s)
	s.find.input.Editor = text.NewEditor("说明 65")
	referenceFrame(t, d, 1280, 742)
	if s.previewScroll < 1000 {
		t.Fatal("fixture should move find to match")
	}
	clickID(t, d, refPaneFindMatchID)
	rp := &s.panels.refPane
	if !rp.open || rp.scroll < 1000 || s.find.open || s.currentReferenceAnchor().Byte != before.Byte {
		t.Fatalf("find side=%v scroll %.1f old %+v main %+v", rp.open, rp.scroll, before, s.currentReferenceAnchor())
	}
}

func TestReferencePaletteSideClickKeepsSelectedTab(t *testing.T) {
	s, d := testDriver(t)
	first := s.session.Current()
	first.Replace("保持在这里")
	other := s.session.NewDocument()
	other.Replace("另一个标签页")
	s.selectDocumentTab(0)
	s.paletteCtrl().open(true, gfx.ID{})
	referenceFrame(t, d, 950, 640)
	clickID(t, d, refPaletteButtons.At(1))
	if s.session.Current() != first || s.panels.refPane.Document != other || s.palette.query != nil {
		t.Fatal("side action activated main row or left the palette open")
	}
}

func TestReferenceDistinctCommandNamesAndIcons(t *testing.T) {
	s, _ := testDriver(t)
	reg := s.cmdReg()
	reading, source := reg.mustSpec(cmdIDViewPinReference), reg.mustSpec(cmdIDViewSplit)
	if reading.zh != "并排阅读" || source.zh != "源码与预览" {
		t.Fatalf("labels: %q, %q", reading.zh, source.zh)
	}
	for _, alias := range []string{"对照", "分栏", "多开", "分屏"} {
		panel := commandPalette{entries: []paletteEntry{decoratedPaletteEntry(reg, cmdIDViewPinReference)}}
		panel.filterQuery(alias)
		if len(panel.results) != 1 {
			t.Fatalf("missing search alias %q", alias)
		}
	}
	if !reading.icon.HasContent() || !source.icon.HasContent() {
		t.Fatal("view artwork missing")
	}
	found := false
	for _, entry := range (menuBarController{state: s}).buildFileMenuEntries() {
		if entry.option.ID == refPaneMenuToggleID {
			found = true
		}
	}
	if !found {
		t.Fatal("reading command missing in document menu")
	}
}
