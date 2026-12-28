package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/chromestate"
)

func TestReferenceToggleScrollSwitchAndNarrow(t *testing.T) {
	s, d := testDriver(t)
	s.panes.Sidebar = false
	s.mode = renderedMode
	a := s.session.Current()
	a.Replace(referenceChapters())
	referenceFrame(t, d, 1280, 760)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	if !rp.open || rp.rect.X <= s.previewRect.X || rp.rect.Width < 350 {
		t.Fatalf("not side by side: %+v %+v", s.previewRect, rp.rect)
	}
	main := s.previewScroll
	if err := d.Scroll(gfx.ScrollEvent{X: rp.rect.X + 48, Y: rp.bodyRect.Y + 80, Precise: true, DeltaY: 540}); err != nil {
		t.Fatal(err)
	}
	if rp.scroll <= 0 || s.previewScroll != main {
		t.Fatalf("scroll not independent: %v %v", rp.scroll, s.previewScroll)
	}
	spot := rp.position()
	clickID(t, d, refPaneOpenTabID)
	referenceFrame(t, d, 1280, 761)
	if rp.rect.X >= s.previewRect.X || rp.scroll > 40 || s.currentReferenceAnchor().Byte != spot.Byte || s.session.Current() != a || len(s.session.Tabs) != 1 {
		t.Fatalf("same document handoff: ref %.2f main %.2f want %+v got %+v", rp.scroll, s.previewScroll, spot, s.currentReferenceAnchor())
	}
	clickID(t, d, refPaneSwapID)
	if rp.rect.X <= s.previewRect.X || s.currentReferenceAnchor().Byte != spot.Byte {
		t.Fatal("swap moved content")
	}
	clickID(t, d, refPaneLayoutID)
	if rp.bodyRect.Y <= s.previewRect.Y || rp.bodyRect.Width != s.previewRect.Width {
		t.Fatalf("not stacked: %+v %+v", rp.rect, s.previewRect)
	}
	clickID(t, d, refPaneLayoutID)
	s.panes.Sidebar = true
	referenceFrame(t, d, 740, 500)
	if rp.bodyRect.Height < 45 || rp.rect.Width != s.previewRect.Width || rp.rect.Y <= s.previewRect.Y {
		t.Fatalf("lost narrow: %+v %+v", rp.rect, s.previewRect)
	}
	s.panes.Sidebar = false
	referenceFrame(t, d, 1280, 760)
	if rp.rect.X <= s.previewRect.X {
		t.Fatal("narrow layout overwrote width preference")
	}
	if !a.Dirty() || a.Text() != referenceChapters() {
		t.Fatal("layout altered original")
	}
}

func TestReferenceSeparateFilesSwapKeepsIndependentDrafts(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	a := s.session.Current()
	a.Replace("我的笔记")
	path := filepath.Join(t.TempDir(), "第二篇.md")
	if err := os.WriteFile(path, []byte("答案"), 0600); err != nil {
		t.Fatal(err)
	}
	referenceFrame(t, d, 1260, 740)
	if !s.openPathInReferencePane(path) {
		t.Fatal("open")
	}
	referenceFrame(t, d, 1260, 742)
	clickID(t, d, refPaneOpenTabID)
	b := s.session.Current()
	rp := &s.panels.refPane
	if b == a || b.Text() != "答案" || rp.Document != a || rp.Source != a.Text() || !rp.layout.Leading {
		t.Fatalf("wrong views: current=%q ref=%q", b.Text(), rp.Source)
	}
	if err := b.EditRange(len(b.Text()), len(b.Text()), "已修改"); err != nil {
		t.Fatal(err)
	}
	referenceFrame(t, d, 1260, 744)
	clickID(t, d, refPaneOpenTabID)
	if s.session.Current() != a || !a.Dirty() || !b.Dirty() || a.Text() != "我的笔记" || rp.Source != "答案已修改" || rp.Document != b {
		t.Fatalf("lost draft %q, %q", a.Text(), rp.Source)
	}
	if !b.Editor.Undo() || b.Text() != "答案" || a.Text() != "我的笔记" {
		t.Fatal("histories merged")
	}
	disk, _ := os.ReadFile(path)
	if string(disk) != "答案" {
		t.Fatal("implicit save")
	}
}

func TestReferenceIMEBlocksTransferAndClose(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	cur := s.session.Current()
	cur.Replace("题干")
	referenceFrame(t, d, 1280, 760)
	clickID(t, d, refPaneToggleID)
	clickID(t, d, renderedRows.At(0))
	if err := d.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	if s.pendingCompositionFocus().IsZero() {
		t.Fatal("need IME fixture")
	}
	s.activateReferencePaneTab()
	s.closeReferencePane()
	rp := &s.panels.refPane
	if !rp.open || rp.layout.Leading || cur.CommittedText() != "题干" || s.pendingCompositionFocus().IsZero() || rp.Source != "题干" {
		t.Fatal("composition disturbed by reference")
	}
}

func TestReferenceSplitModeNoThirdColumn(t *testing.T) {
	s, d := testDriver(t)
	s.session.Current().Replace(referenceChapters())
	s.cmdReg().setViewMode(splitMode)
	referenceFrame(t, d, 1400, 780)
	clickID(t, d, refPaneToggleID)
	if !s.panels.refPane.open || s.mode == splitMode || s.sourceRect.Width > 0 {
		t.Fatal("three columns")
	}
	clickID(t, d, refPaneToggleID)
	if s.panels.refPane.open || s.mode != splitMode || s.sourceRect.Width <= 0 {
		t.Fatal("lost original source preview")
	}
}

func TestReferenceSearchAndReturnWithoutMovingEditor(t *testing.T) {
	s, d := testDriver(t)
	doc := s.session.Current()
	doc.Replace(referenceChapters())
	s.mode = readMode
	referenceFrame(t, d, 1320, 750)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	prior := rp.position()
	clickID(t, d, refPaneFindID)
	if s.palette.query == nil {
		t.Fatal("no reference search")
	}
	s.palette.query.Insert("说明 61")
	s.paletteCtrl().filter()
	if len(s.palette.results) != 1 {
		t.Fatalf("hits = %d", len(s.palette.results))
	}
	s.paletteCtrl().finish(0)
	referenceFrame(t, d, 1320, 752)
	if rp.scroll < 1800 || s.previewScroll > 2 || doc.CommittedText() != referenceChapters() {
		t.Fatalf("wrong search view: %v %v", rp.scroll, s.previewScroll)
	}
	clickID(t, d, refPaneBackID)
	if rp.position().Byte != prior.Byte {
		t.Fatalf("back=%+v", rp.position())
	}
}

func TestReferenceClipboardAndSlide(t *testing.T) {
	s, d := testDriver(t)
	s.session.Current().Replace("第一行\n\n" + strings.Repeat("另一段内容\n\n", 120))
	referenceFrame(t, d, 1200, 800)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	if x := s.onShortcut(gfx.KeyEvent{Target: refPaneBodyID, Modifiers: primaryModifier(), Text: "a"}); !x.Handled {
		t.Fatal("select all")
	}
	x := s.onShortcut(gfx.KeyEvent{Target: refPaneBodyID, Modifiers: primaryModifier(), Text: "c"})
	if !x.Handled || !strings.HasPrefix(x.ClipboardText, "第一行") {
		t.Fatalf("missing first paragraph, text %.30q selection %+v", x.ClipboardText, rp.reading.Selection)
	}
	before := rp.rect.Width
	if !s.onPaneKey(gfx.KeyEvent{Target: refPaneDividerID, Key: gfx.KeyRight}).Handled {
		t.Fatal("key resize")
	}
	referenceFrame(t, d, 1200, 801)
	if rp.rect.Width >= before {
		t.Fatal("did not resize")
	}
	a := chromestate.ReferenceAnchor{Byte: strings.Index(rp.Source, "另一段")}
	rp.target = &a
	referenceFrame(t, d, 1200, 802)
	if rp.scroll <= 0 {
		t.Fatal("jump")
	}
}

func TestReferenceSelectAllIncludesOffscreenText(t *testing.T) {
	s, d := testDriver(t)
	s.mode = readMode
	doc := s.session.Current()
	doc.Replace("首页\n\n" + strings.Repeat("相同内容\n\n", lazyPreviewThreshold+50) + "末页")
	referenceFrame(t, d, 1280, 800)
	clickID(t, d, refPaneToggleID)
	s.onShortcut(gfx.KeyEvent{Target: refPaneBodyID, Modifiers: primaryModifier(), Text: "a"})
	x := s.onShortcut(gfx.KeyEvent{Target: refPaneBodyID, Modifiers: primaryModifier(), Text: "c"})
	if count := strings.Count(x.ClipboardText, "相同内容"); count != lazyPreviewThreshold+50 || !strings.HasPrefix(x.ClipboardText, "首页") || !strings.HasSuffix(x.ClipboardText, "末页") {
		t.Fatalf("copied %d intermediate blocks, expected %d", count, lazyPreviewThreshold+50)
	}
}

func TestReferenceHeadingsFromDifferentDocument(t *testing.T) {
	s, d := testDriver(t)
	s.session.Current().Replace("writing")
	path := filepath.Join(t.TempDir(), "answer.md")
	if err := os.WriteFile(path, []byte("# 参考答案\n\n## 第 18 题\n\n文字"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openPathInReferencePane(path) {
		t.Fatal(s.message)
	}
	referenceFrame(t, d, 1250, 742)
	clickID(t, d, refPaneFindID)
	s.paletteCtrl().filter()
	if len(s.palette.results) != 2 {
		t.Fatalf("headings = %d", len(s.palette.results))
	}
}

func TestReferenceDragCopyStaysInPane(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	doc := s.session.Current()
	source := "# 标题\n\nBody **bold** text\n\nTail\n"
	doc.Replace(source)
	referenceFrame(t, d, 1380, 800)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	a, ok := rp.preview.blocks[0].view.CaretAt(0)
	b, ok2 := rp.preview.blocks[1].view.CaretAt(len("Body bold"))
	if !ok || !ok2 {
		t.Fatal("missing text positions")
	}
	if err := d.Press(a.X, a.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(b.X, b.Y+3); err != nil {
		t.Fatal(err)
	}
	if err := d.Release(b.X, b.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if rp.reading.Selection.Empty() {
		t.Fatal("drag empty")
	}
	if _, err := d.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if d.Clipboard() != "标题\nBody bold" || doc.Text() != source || s.selection.active {
		t.Fatalf("wrong drag selection: %q", d.Clipboard())
	}
	if _, err := d.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	if s.palette.mode != paletteModeReference || s.find.open {
		t.Fatalf("find targeted wrong pane")
	}
}

func TestReferenceReflowPreservesBothAnchors(t *testing.T) {
	s, d := testDriver(t)
	s.mode = readMode
	s.panes.Sidebar = false
	s.session.Current().Replace(strings.Repeat(strings.Repeat("长文阅读，段落在改变宽度时会重新换行。", 14)+"\n\n", 55))
	referenceFrame(t, d, 1350, 800)
	s.previewScroll = s.preview.blocks[17].top
	old := s.currentReferenceAnchor()
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	if s.currentReferenceAnchor().Byte != old.Byte || rp.position().Byte != old.Byte {
		t.Fatalf("on enter wanted %d main=%d ref=%d", old.Byte, s.currentReferenceAnchor().Byte, rp.position().Byte)
	}
	rp.scroll = rp.preview.blocks[38].top
	right := rp.position()
	referenceFrame(t, d, 940, 720)
	if s.currentReferenceAnchor().Byte != old.Byte || rp.position().Byte != right.Byte {
		t.Fatalf("resize: %d/%d", s.currentReferenceAnchor().Byte, rp.position().Byte)
	}
	clickID(t, d, refPaneToggleID)
	if s.currentReferenceAnchor().Byte != old.Byte {
		t.Fatalf("on close wanted %d, got %d", old.Byte, s.currentReferenceAnchor().Byte)
	}
	clickID(t, d, refPaneToggleID)
	if rp.position().Byte != right.Byte {
		t.Fatal("second position forgotten")
	}
}

func TestReferenceCaretBeforeAndAfterToggle(t *testing.T) {
	s, d := testDriver(t)
	doc := s.session.Current()
	doc.Replace("题干继续写。\n\n正文二")
	s.mode = renderedMode
	referenceFrame(t, d, 1360, 800)
	clickID(t, d, renderedRows.At(0))
	s.rich.input.MoveTo(2, false)
	clickID(t, d, refPaneToggleID)
	if err := d.Type("甲"); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != "题干甲继续写。\n\n正文二" {
		t.Fatalf("typing after open: %q", doc.Text())
	}
	clickID(t, d, refPaneCloseID)
	if err := d.Type("乙"); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != "题干甲乙继续写。\n\n正文二" {
		t.Fatalf("typing after close: %q", doc.Text())
	}
}

func TestReferenceEditHereKeepsEachCaretAndOneUndo(t *testing.T) {
	s, d := testDriver(t)
	s.mode = renderedMode
	doc := s.session.Current()
	doc.Replace("题干继续写。\n\n" + referenceChapters())
	referenceFrame(t, d, 1280, 740)
	clickID(t, d, renderedRows.At(0))
	s.rich.input.MoveTo(2, false)
	original := doc.Text()
	at := strings.Index(original, "## 第 46 题")
	if !s.referenceDocument(doc, at) {
		t.Fatal("failed to display second location")
	}
	referenceFrame(t, d, 1280, 742)
	clickID(t, d, refPaneOpenTabID)
	if !s.rich.active || s.rich.input == nil || s.rich.input.String() != "第 46 题" {
		t.Fatalf("no active editor at target: %v index=%d", s.rich.active, s.rich.index)
	}
	if err := d.Type("解析"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Text(), "第 46 题解析") || len(s.session.Tabs) != 1 {
		t.Fatal("typing on the other side did not update the original")
	}
	clickID(t, d, refPaneOpenTabID)
	if !s.rich.active || s.rich.input.String() != "题干继续写。" || s.rich.input.Caret() != 2 {
		t.Fatalf("original caret not restored, active %v index %d", s.rich.active, s.rich.index)
	}
	if _, err := d.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != original {
		t.Fatal("undo included view operations or used a different history")
	}
}

func TestReferenceReadOnlyTransitionMaintainsLock(t *testing.T) {
	s, d := testDriver(t)
	s.mode = readMode
	a := s.session.Current()
	a.Replace("只读查阅")
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("文档乙"), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openPathInReferencePane(path) {
		t.Fatal("could not display")
	}
	referenceFrame(t, d, 1280, 740)
	clickID(t, d, refPaneOpenTabID)
	if s.mode != readMode || s.session.Current() == a || s.panels.refPane.Document != a || s.rich.active {
		t.Fatalf("lock lost mode=%v", s.mode)
	}
}

func TestReferenceManualScrollSurvivesEmbed(t *testing.T) {
	s, d := testDriver(t)
	root := t.TempDir()
	doc := filepath.Join(root, "guide.md")
	if err := os.WriteFile(doc, []byte("开头\n\n![[inner]]\n\n结尾\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "inner.md"), []byte(referenceChapters()), 0600); err != nil {
		t.Fatal(err)
	}
	m5OpenWorkspace(t, d, root)
	m5OpenFile(t, d, doc)
	s.mode = readMode
	referenceFrame(t, d, 1300, 740)
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1300, 742)
	rp := &s.panels.refPane
	if rp.extent < 2000 {
		t.Fatal("fixture needs expanded content")
	}
	rp.scroll = 1100
	referenceFrame(t, d, 1300, 742)
	if rp.scroll < 1098 || rp.scroll > 1102 {
		t.Fatalf("scroll snapped to start of embed %.1f", rp.scroll)
	}
}

func TestReferenceLayoutMatchesTypographyAndPreservesSelection(t *testing.T) {
	s, d := testDriver(t)
	s.mode = readMode
	doc := s.session.Current()
	doc.Replace("段落 with English\n\n## 章节\n\n| 名称 | 数值 |\n|---|---|\n| 文本 | 18 |")
	s.preferences.CJKVisualSpacing = true
	s.preferences.TableAutoWidth = false
	referenceFrame(t, d, 1360, 800)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	if !rp.preview.cjkVisualSpacing || !rp.preview.equalTableColumns || rp.preview.editingInline != -1 {
		t.Fatal("layout did not honor reading preferences")
	}
	s.preferences.CJKVisualSpacing = false
	s.preferences.TableAutoWidth = true
	referenceFrame(t, d, 1360, 800)
	if rp.preview.cjkVisualSpacing || rp.preview.equalTableColumns {
		t.Fatal("stale layout after preferences change")
	}
}

func TestReferenceDividerDragThenReset(t *testing.T) {
	s, d := testDriver(t)
	s.session.Current().Replace("可拖动分隔线")
	s.panes.Sidebar = false
	referenceFrame(t, d, 1300, 800)
	clickID(t, d, refPaneToggleID)
	rp := &s.panels.refPane
	for _, stacked := range []bool{false, true} {
		if stacked {
			clickID(t, d, refPaneLayoutID)
		}
		hit, ok := findHitBounds(d, refPaneDividerID)
		if !ok {
			t.Fatal("missing divider")
		}
		x, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
		old := rp.geometry.Divider
		if err := d.Press(x, y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if stacked {
			y += 55
		} else {
			x += 55
		}
		if err := d.Move(x, y); err != nil {
			t.Fatal(err)
		}
		if err := d.Release(x, y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if moved := rp.geometry.Divider - old; moved < 54 || moved > 56 {
			t.Fatalf("stacked=%t moved %v", stacked, moved)
		}
		if err := d.DoubleClick(x, y); err != nil {
			t.Fatal(err)
		}
		if rp.geometry.Divider != old {
			t.Fatal("double-click did not center divider")
		}
	}
}

func TestReferenceShortcutSwitchesAndRestores(t *testing.T) {
	s, d := testDriver(t)
	cur := s.session.Current()
	cur.Replace(referenceChapters())
	s.mode = renderedMode
	referenceFrame(t, d, 1320, 780)
	chord := primaryModifier() | gfx.ModifierAlt
	press := func(char rune) {
		t.Helper()
		if _, err := d.ShortcutChord(chord, char); err != nil {
			t.Fatal(err)
		}
	}
	press('p')
	rp := &s.panels.refPane
	if !rp.open || rp.Document != cur || s.mode != renderedMode {
		t.Fatal("shortcut should open the same draft")
	}
	rp.scroll = 655
	press('p')
	if rp.open {
		t.Fatal("toggle failed")
	}
	press('p')
	if !rp.open || rp.scroll < 653 || rp.scroll > 657 {
		t.Fatalf("reopen lost position: %.2f", rp.scroll)
	}
	action := s.cmdReg().mustSpec(cmdIDViewPinReference).action
	label := s.preferences.Shortcuts.Label(action)
	hint, ok := findHitBounds(d, refPaneToggleID)
	if !ok || label == "" || !strings.Contains(hint.Hint, label) || s.cmdReg().paletteEntry(cmdIDViewPinReference).shortcut != label {
		t.Fatalf("shortcut missing: %q %q", label, hint.Hint)
	}
	custom, err := s.preferences.Shortcuts.Bind(action, keymap.Chord{Modifiers: chord, Char: 'r'})
	if err != nil {
		t.Fatal(err)
	}
	s.preferences.Shortcuts = custom
	press('p')
	if !rp.open {
		t.Fatal("old binding remained active")
	}
	press('r')
	if rp.open {
		t.Fatal("custom binding ignored")
	}
}
