package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/session"
)

func TestListTemplateNativeFileAndHistory(t *testing.T) {
	s, d, path, before := renderedSourceCollisionFixture(t, "1. 拟稿\n   1. 素材\n2. 审核\n\n小结\n\n1. 定稿\n", false, 1240)
	defer s.shutdownBackground()
	doc := s.session.Current()
	s.settingsStore = &session.PreferencesStore{Path: filepath.Join(t.TempDir(), "state", "preferences.json")}
	clickID(t, d, renderedRows.At(0))
	clickID(t, d, listMarkerButtons.At(0))
	clickID(t, d, listStyleCards.At(1))
	m1Shortcut(t, d, primaryModifier(), 'z')
	if doc.Dirty() || s.preview.lists.Label(0) != "1." {
		t.Fatalf("undo %q %s", s.preview.lists.Label(0), doc.Text())
	}
	m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
	if got := s.preview.lists.Label(0); doc.Dirty() || got != "一、" {
		t.Fatalf("redo %q", got)
	}
	if err := s.session.Save(s.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, before) {
		t.Fatalf("saved formatting changed document: %q", actual)
	}
	clickID(t, d, listMarkerButtons.At(4))
	clickID(t, d, listSequenceID)
	if got := s.preview.lists.Label(4); got != "三、" {
		t.Fatalf("continuation %q %s", got, doc.Text())
	}
	if err := s.session.Save(s.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	expected := bytes.Replace(before, []byte("1. 定稿"), []byte("3. 定稿"), 1)
	if actual, err := os.ReadFile(path); err != nil || !bytes.Equal(actual, expected) {
		t.Fatalf("unexpected save %q", actual)
	}
	again, err := session.New().Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v := again.ListView(s.settingsStore, s.preferences, nil)
	if !v.Linked(1) || v.Style(1) != "chinese" {
		t.Fatalf("missing restored group: %+v", v)
	}
}

func TestListTemplateAcrossReferenceAndSeparateDrafts(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	a := s.session.Current()
	const source = "1. 摘要\n   1. 重点\n"
	a.Replace(source)
	clickID(t, d, renderedModeID)
	clickID(t, d, listMarkerButtons.At(0))
	clickID(t, d, listStyleCards.At(1))
	s.pinCurrentToReferencePane()
	referenceFrame(t, d, 1420, 800)
	rp := &s.panels.refPane
	if !rp.open || rp.preview.lists.Label(1) != "（一）" {
		t.Fatalf("reference marker %q", rp.preview.lists.Label(1))
	}
	b := s.session.NewDocument()
	b.Replace(source)
	s.resetDocumentView()
	referenceFrame(t, d, 1420, 802)
	if got := s.preview.lists.Label(0); got != "1." || rp.preview.lists.Label(0) != "一、" {
		t.Fatalf("shared across drafts: main=%s ref=%s", got, rp.preview.lists.Label(0))
	}
}
func TestListTemplateCompositionGuard(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	doc := s.session.Current()
	doc.Replace("1. 写作")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	_, err := s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextSetMarked, Text: "草稿"})
	if err != nil {
		t.Fatal(err)
	}
	if !s.rich.richComposing() {
		t.Fatal("no marked text")
	}
	s.menuCtrl().openList(true, gfx.Rect{}, -1)
	if !s.chrome.formatMenu.trigger.IsZero() || doc.Text() != "1. 写作" || !s.rich.richComposing() {
		t.Fatal("picker accepted composition")
	}
	_, err = s.onRenderedTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCancelComposition})
	if err != nil || doc.Text() != "1. 写作" {
		t.Fatal("IME cancellation changed source")
	}
}
func TestListTemplateCreationSingleUndoRedo(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	doc := s.session.Current()
	doc.Replace("文稿")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	clickID(t, d, formatOrderedPickerID)
	clickID(t, d, listStyleCards.At(1))
	m1Shortcut(t, d, primaryModifier(), 'z')
	if doc.Text() != "文稿" {
		t.Fatalf("undo split into two edits: %q", doc.Text())
	}
	m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
	if got := s.preview.lists.Label(0); !strings.HasPrefix(doc.Text(), "1. ") || got != "一、" {
		t.Fatalf("redo %s, marker %q", doc.Text(), got)
	}
}
func TestListTemplateKeyboardDefaultAndNarrowLayout(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	s.session.Current().Replace("- 收藏\n  - 书\n\n## 场地\n\n1. 第一场")
	clickID(t, d, renderedModeID)
	if err := d.Resize(640, 530); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, listMarkerButtons.At(3))
	if _, ok := findHitBounds(d, listSequenceID); ok {
		t.Fatal("crossed section heading")
	}
	if err := d.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(3); got != "一、" {
		t.Fatalf("keyboard confirm: %q", got)
	}
	clickID(t, d, listMarkerButtons.At(0))
	if err := d.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeySpace, 0); err != nil {
		t.Fatal(err)
	}
	if !s.chrome.formatMenu.list.SetDefault {
		t.Fatal("default is unreachable by keyboard")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if s.preferences.UnorderedListStyle != "" {
		t.Fatal("cancel modified default")
	}
}

func TestListTemplateLongChineseMarkersFitAndStayAligned(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace("19. 设备\n20. 时间\n21. 安排\n")
	s.panes.Sidebar = false
	s.panes.Outline = false
	clickID(t, d, renderedModeID)
	if err := d.Resize(680, 550); err != nil {
		t.Fatal(err)
	}
	before := hitBounds(t, d, listMarkerButtons.At(0))
	clickID(t, d, listMarkerButtons.At(0))
	h := hitBounds(t, d, listStyleCards.At(1))
	if err := d.Move(h.X+4, h.Y+5); err != nil {
		t.Fatal(err)
	}
	preview := hitBounds(t, d, listMarkerButtons.At(0))
	if before.X+before.Width != preview.X+preview.Width {
		t.Fatal("hover moved text")
	}
	clickID(t, d, listStyleCards.At(1))
	left := float32(-1)
	seen := 0
	for _, label := range d.Snapshot().Texts {
		switch label.Value {
		case "十九、", "二十、", "二十一、":
			if label.Bounds.X < s.previewRect.X {
				t.Errorf("clipped marker %q at %.2f (clip %.2f)", label.Value, label.Bounds.X, s.previewRect.X)
			}
			edge := label.Bounds.X + label.Bounds.Width
			if left >= 0 && edge != left {
				t.Logf("right edges %f vs %f", edge, left)
				if delta := edge - left; delta > 1 || delta < -1 {
					t.Fatal("markers not aligned")
				}
			}
			left = edge
			seen++
		}
	}
	if seen != 3 {
		t.Fatalf("expected three markers, got %d", seen)
	}
}

func TestListTemplateToggleMiddleItemOnly(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	doc := s.session.Current()
	const original = "1. 甲\n2. 乙\n3. 丙\n"
	doc.Replace(original)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(1))
	clickID(t, d, formatOrderedListID)
	if got := doc.Text(); got != "1. 甲\n\n乙\n\n3. 丙\n" {
		t.Fatalf("middle merged with its neighbors: %q", got)
	}
	if len(s.parsed.Blocks) != 3 || s.preview.lists.Label(1) != "" || s.preview.lists.Label(2) != "3." {
		t.Fatal("lost paragraph boundaries")
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if doc.Text() != original {
		t.Fatal("not atomic")
	}
}

func TestListTemplateContinueOnParagraph(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	doc := s.session.Current()
	const original = "1. 甲\n2. 乙\n\n备注。\n\n丙"
	doc.Replace(original)
	clickID(t, d, renderedModeID)
	clickID(t, d, listMarkerButtons.At(0))
	clickID(t, d, listStyleCards.At(1))
	clickID(t, d, renderedRows.At(3))
	clickID(t, d, formatOrderedPickerID)
	clickID(t, d, listSequenceID)
	if doc.Text() != "1. 甲\n2. 乙\n\n备注。\n\n3. 丙" || s.preview.lists.Label(3) != "三、" {
		t.Fatalf("paragraph resume %q / %q", doc.Text(), s.preview.lists.Label(3))
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if doc.Text() != original {
		t.Fatal("not atomic")
	}
}

func TestListTemplateMarkerAfterTypingAboveList(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	doc.Replace("开头\n\n1. 清单\n\n" + strings.Repeat("很长的正文，供增量排版。\n\n", 1200))
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	if err := d.Type("新增一段长度超过标记范围的文字"); err != nil {
		t.Fatal(err)
	}
	before := doc.Text()
	clickID(t, d, listMarkerButtons.At(1))
	if s.chrome.formatMenu.list.Group != 0 {
		t.Fatal("stale marker offset targeted a paragraph")
	}
	clickID(t, d, listStyleCards.At(1))
	if doc.Text() != before || s.preview.lists.Label(1) != "一、" {
		t.Fatal("changed the writing caret's paragraph instead of requested list")
	}
}

func TestListTemplateReopenKeepsStyleAfterEditingText(t *testing.T) {
	s, d, path, _ := renderedSourceCollisionFixture(t, "1. 开篇\n\n约稿\n\n1. 结尾\n", false, 1250)
	defer s.shutdownBackground()
	store := &session.PreferencesStore{Path: filepath.Join(t.TempDir(), "state", "preferences.json")}
	s.settingsStore = store
	clickID(t, d, listMarkerButtons.At(2))
	clickID(t, d, listStyleCards.At(1))
	clickID(t, d, renderedRows.At(0))
	if err := d.Type("补记"); err != nil {
		t.Fatal(err)
	}
	if err := s.session.Save(s.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	again, err := session.New().Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v := again.ListView(store, s.preferences, nil)
	if v.Style(0) != "ordered-dot" || v.Style(1) != "chinese" {
		t.Fatal("lost style on re-open")
	}
}

func TestListTemplatePointerAndKeyboardAgree(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.session.Current().Replace("1. 甲")
	clickID(t, d, renderedModeID)
	clickID(t, d, listMarkerButtons.At(0))
	card := hitBounds(t, d, listStyleCards.At(1))
	if err := d.Move(card.X+4, card.Y+4); err != nil {
		t.Fatal(err)
	}
	if s.preview.lists.Label(0) != "一、" {
		t.Fatal("missing hover")
	}
	if err := d.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(0); got != "（一）" {
		t.Errorf("keyboard preview was %q", got)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(0); got != "（一）" {
		t.Errorf("keyboard commit was %q", got)
	}
	clickID(t, d, listMarkerButtons.At(0))
	if err := d.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(card.X+6, card.Y+7); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(0); got != "一、" {
		t.Fatalf("hovered card lost to stale key %q", got)
	}
}
func TestListTemplateMainProtectsNestedBlock(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	doc := s.session.Current()
	const source = "- A\n\n  > 引用"
	doc.Replace(source)
	doc.Editor.MoveTo(3, false)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, formatOrderedListID)
	if doc.Text() != source {
		t.Fatalf("orphaned nested block: %q", doc.Text())
	}
}
func TestListTemplatePreferenceWarningPreservesText(t *testing.T) {
	s, d, path, _ := renderedSourceCollisionFixture(t, "1. 计划\n", false, 1200)
	defer s.shutdownBackground()
	file := filepath.Join(t.TempDir(), "no-directory")
	if err := os.WriteFile(file, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	s.settingsStore = &session.PreferencesStore{Path: filepath.Join(file, "prefs.json")}
	clickID(t, d, listMarkerButtons.At(0))
	clickID(t, d, listStyleCards.At(1))
	if s.toast.tone != feedbackWarning || !strings.Contains(s.toast.label, "样式") {
		t.Errorf("no style warning: %+v", s.toast)
	}
	clickID(t, d, renderedRows.At(0))
	if err := d.Type("更新"); err != nil {
		t.Fatal(err)
	}
	s.saveActive(false)
	if s.toast.tone != feedbackWarning || !strings.Contains(s.toast.label, "样式") {
		t.Errorf("no warning on save: %+v", s.toast)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Contains(b, []byte("更新")) || s.session.Current().Dirty() {
		t.Fatalf("save %q: %v", b, err)
	}
}
