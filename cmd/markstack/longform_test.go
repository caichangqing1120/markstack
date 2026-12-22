package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/editorcore"
	"markstack/internal/markdownview"
	"markstack/internal/publication"
	"markstack/internal/session"
)

func TestExperienceEditTrail(t *testing.T) {
	s := newModel()
	d := s.session.Current()
	d.ResetCleanContent("draft.md", "# 引言\r\n\r\n正文\r\n\r\n# 结尾\r\n\r\n另一段")
	s.resetDocumentView()
	syncLongDocument(s)
	first := strings.Index(d.Text(), "正")
	if err := d.EditRange(first, first, "写"); err != nil {
		t.Fatal(err)
	}
	d.Editor.MoveTo(0, false)
	s.recordNavPoint()
	view := syncLongDocument(s)
	if !reflect.DeepEqual(view.position.Edits, []int{first + len("写")}) {
		t.Fatalf("actual edit position = %v", view.position.Edits)
	}
	last := strings.Index(d.Text(), "另")
	if err := d.EditRange(last, last, "再"); err != nil {
		t.Fatal(err)
	}
	syncLongDocument(s)
	if err := d.EditRange(first, first, "补"); err != nil {
		t.Fatal(err)
	}
	syncLongDocument(s)
	if got, want := view.position.Edits, []int{first + len("补"), last + len("再补")}; !reflect.DeepEqual(got, want) {
		t.Fatalf("recent paragraphs should be unique and rebased %v want %v", got, want)
	}
	before := append([]int(nil), view.position.Edits...)
	d.Editor.SetMarkedText("草稿", text.Range{Start: 2, End: 2})
	syncLongDocument(s)
	if revealExperienceOffset(s, last) || !d.Composing() {
		t.Fatal("jump interrupted composition")
	}
	d.Editor.CancelComposition()
	if got := syncLongDocument(s).position.Edits; !reflect.DeepEqual(got, before) {
		t.Fatalf("IME changed history %v", got)
	}
	if !revealExperienceOffset(s, before[1]) || d.Editor.ByteOffset(d.Editor.Caret()) != before[1] {
		t.Fatal("recent edit did not restore byte caret")
	}
	s.newDocument()
	if got := syncLongDocument(s).position.Edits; len(got) != 0 {
		t.Fatalf("edit trail bled across tabs %v", got)
	}
	s.session.Active = 0
	s.resetDocumentView()
	if got := syncLongDocument(s).position.Edits; !reflect.DeepEqual(got, before) {
		t.Fatalf("tab switch lost edit trail %v", got)
	}
}

func TestExperienceEditTrailClosedViewAndScrollMarks(t *testing.T) {
	s, driver := testDriver(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "长文.md")
	src := "# 位置\r\n\r\n" + strings.Repeat("第一段\r\n\r\n", 80) + "# 末尾\r\n\r\n正文"
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	d := s.session.Current()
	s.mode = splitMode
	if err := driver.Resize(1100, 650); err != nil {
		t.Fatal(err)
	}
	at := strings.Index(src, "正文")
	if err := d.EditRange(at, at, "新"); err != nil {
		t.Fatal(err)
	}
	if err := s.session.Save(s.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	d.Editor.MoveTo(0, false)
	s.panels.publication.status = publicationStatus{documentID: d.ID, path: d.Path, source: d.Text(), issues: []publication.Issue{{Start: at, End: at + 3, ZH: "标题", EN: "Heading"}}}
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{sourceEditMarks.At(0), sourceIssueMarks.At(0), previewEditMarks.At(0), previewIssueMarks.At(0)} {
		if !m3HasHit(driver, id) {
			t.Fatalf("missing mark %v", id)
		}
	}
	clickID(t, driver, sourceIssueMarks.At(0))
	if d.Editor.ByteOffset(d.Editor.Caret()) != at {
		t.Fatal("issue mark failed to reveal source")
	}
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	s.source.SetScrollY(156)
	runeCaret := d.Editor.Caret()
	if !s.session.RequestClose(s.session.Active) {
		t.Fatal("close clean tab")
	}
	s.resetDocumentView()
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	if s.session.Current().Editor.Caret() != runeCaret || s.mode != splitMode {
		t.Fatalf("reopen lost mode/caret %v %d", s.mode, s.session.Current().Editor.Caret())
	}
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if s.source.ScrollY() != 156 {
		t.Fatalf("scroll not restored %v", s.source.ScrollY())
	}
}

func TestExperienceOutlineFoldSelectionAndSearch(t *testing.T) {
	s, driver := testDriver(t)
	d := s.session.Current()
	src := "# 头\r\n\r\n一\r\n\r\n## 子节\r\n\r\n隐字\r\n\r\n# 末尾\r\n"
	d.ResetCleanContent("选区.md", src)
	s.resetDocumentView()
	s.mode = splitMode
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	at := strings.Index(src, "隐字")
	d.Editor.SetSelection(text.Range{Start: 0, End: d.Editor.RuneIndex(at) + 1})
	if !toggleSectionFold(s, 0) || d.Editor.Selection() != (text.Range{}) {
		t.Fatal("selection remained hidden")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	s.find.input.Editor = text.NewEditor("隐字")
	openDocumentFind(s)
	syncDocumentFind(s)
	if len(syncLongDocument(s).position.Folded) != 0 || d.Editor.ByteOffset(d.Editor.Selection().Start) != at {
		t.Fatal("search target remains hidden")
	}
	d.Editor.SetMarkedText("草稿", text.Range{Start: 2, End: 2})
	if toggleSectionFold(s, 0) || !d.Composing() {
		t.Fatal("fold changed IME preedit")
	}
	d.Editor.CancelComposition()
	if d.Text() != src || d.Dirty() {
		t.Fatal("fold changed the source")
	}
}

func TestExperienceEditTrailRestoresOnlyMatchingSource(t *testing.T) {
	store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	root := t.TempDir()
	path := filepath.Join(root, "长文.md")
	src := "# 开头\n\n秘密正文\n\n## 章节\n\n第三行\n\n# 终章\n\n结尾"
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	s := newModel()
	if err := s.enableSessionManifest(store, true); err != nil {
		t.Fatal(err)
	}
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	d := s.session.Current()
	offset := strings.Index(src, "结尾")
	d.Editor.MoveTo(d.Editor.RuneIndex(offset), false)
	s.mode = readMode
	s.previewScroll = 164
	if !toggleSectionFold(s, 0) {
		t.Fatal("cannot fold first section")
	}
	if err := s.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path)
	if err != nil || strings.Contains(string(data), "秘密正文") || strings.Contains(string(data), "终章") {
		t.Fatalf("body in view metadata %q, %v", data, err)
	}
	reload := func() *model {
		t.Helper()
		s := newModel()
		if err := s.enableSessionManifest(store, true); err != nil {
			t.Fatal(err)
		}
		return s
	}
	restored := reload()
	if got := restored.session.Current(); got.Editor.ByteOffset(got.Editor.Caret()) != offset || restored.mode != readMode || restored.previewScroll != 164 || len(syncLongDocument(restored).position.Folded) != 1 {
		t.Fatalf("mode=%v caret=%d scroll=%v view=%+v", restored.mode, got.Editor.Caret(), restored.previewScroll, syncLongDocument(restored).position)
	}
	if err := restored.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	moved := "新增段落\n\n" + src
	if err := os.WriteFile(path, []byte(moved), 0600); err != nil {
		t.Fatal(err)
	}
	changed := reload()
	if got := changed.session.Current(); got.Editor.ByteOffset(got.Editor.Caret()) != strings.Index(moved, "# 终章") || changed.previewScroll != 0 || len(syncLongDocument(changed).position.Folded) != 0 {
		t.Fatalf("unsafe external recovery %+v", syncLongDocument(changed).position)
	}
	if err := changed.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# 终章\n\n"+moved), 0600); err != nil {
		t.Fatal(err)
	}
	repeated := reload()
	if repeated.session.Current().Editor.Caret() != 0 {
		t.Fatal("duplicated heading is not a reliable anchor")
	}
	if err := repeated.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
}

func TestExperienceOutlineFold(t *testing.T) {
	s, driver := testDriver(t)
	d := s.session.Current()
	src := "# 甲\n\n段落\n\n## 子节\n\n隐藏\n\n# 甲\n\n末尾"
	d.ResetCleanContent("正文.md", src)
	s.resetDocumentView()
	s.mode = renderedMode
	if err := driver.Resize(980, 670); err != nil {
		t.Fatal(err)
	}
	if !toggleSectionFold(s, 1) || !toggleSectionFold(s, 0) {
		t.Fatal("nested fold failed")
	}
	if err := driver.Resize(980, 670); err != nil {
		t.Fatal(err)
	}
	if len(s.preview.blocks) != 6 || !s.preview.blocks[3].folded || s.preview.blocks[4].folded || s.preview.blocks[1].height != 0 {
		t.Fatalf("hidden projection did not preserve indices, blocks=%d", len(s.preview.blocks))
	}
	if !toggleSectionFold(s, 0) {
		t.Fatal("unfold")
	}
	if err := driver.Resize(980, 670); err != nil {
		t.Fatal(err)
	}
	if s.preview.blocks[1].folded || !s.preview.blocks[3].folded {
		t.Fatal("outer unfold discarded inner fold")
	}
	if !revealExperienceOffset(s, strings.Index(src, "隐藏")) {
		t.Fatal("hidden jump failed")
	}
	if err := driver.Resize(980, 670); err != nil {
		t.Fatal(err)
	}
	if s.preview.blocks[3].folded || !s.rich.active || s.rich.index != 3 || d.Text() != src || d.Dirty() {
		t.Fatal("jump did not reveal hidden source unchanged")
	}
	s.outlines = markdownview.OutlineOf(src)
	initial, _ := s.captureNavPoint()
	if !s.onKey(gfx.KeyEvent{Key: gfx.KeySpace, Target: outlineRows.At(2)}).Handled {
		t.Fatal("hold preview")
	}
	if !s.onKey(gfx.KeyEvent{Key: gfx.KeySpace, Target: outlineRows.At(2), Release: true}).Handled {
		t.Fatal("release preview")
	}
	if final, _ := s.captureNavPoint(); final != initial {
		t.Fatalf("temporary preview moved caret %+v -> %+v", initial, final)
	}
}

func TestExperienceOutlineFoldPointerAndScroll(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	d := s.session.Current()
	src := "# 起点\n\n第一段\n\n# 远处\n\n" + strings.Repeat("一二三四五六七八九十\n\n", 40) + "# 最后\n\n结尾"
	d.ResetCleanContent("长文.md", src)
	d.Editor.SetSelection(text.Range{Start: 2, End: 4})
	s.resetDocumentView()
	s.mode = editMode
	s.panes.Outline = true
	if err := driver.Resize(1200, 720); err != nil {
		t.Fatal(err)
	}
	var x, y float32
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == outlineRows.At(1) {
			x, y = hit.Bounds.X+8, hit.Bounds.Y+12
		}
	}
	if x == 0 {
		t.Fatal("missing outline row")
	}
	selection, caret, scroll := d.Editor.Selection(), d.Editor.Caret(), s.source.ScrollY()
	if selection != (text.Range{Start: 2, End: 4}) {
		t.Fatalf("lost selection before press: %v", selection)
	}
	if err := driver.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(410 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if s.outlinePanel.peek.index != 1 || s.outlinePanel.peek.summary == "" || !strings.Contains(s.outlinePanel.peek.summary, "400") {
		t.Fatalf("hover peek failed: %+v", s.outlinePanel.peek)
	}
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if !s.outlinePanel.peek.longPress {
		t.Fatal("long press did not show preview")
	}
	if err := driver.Release(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if s.outlinePanel.peek.longPress || d.Editor.Caret() != caret || d.Editor.Selection() != selection || s.source.ScrollY() != scroll || d.Text() != src {
		t.Fatalf("long-press release changed view: caret=%d selection=%v scroll=%v", d.Editor.Caret(), d.Editor.Selection(), s.source.ScrollY())
	}
	if err := driver.Move(x, y); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, outlineBodyFolds.At(1))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(s.preview.folds) != 1 || s.source.MaxScrollY() > 0 {
		t.Fatalf("long section still visible %+v, scroll=%v", s.preview.folds, s.source.MaxScrollY())
	}
	clickID(t, driver, sourceFoldBadges.At(1))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(s.preview.folds) != 0 || s.source.MaxScrollY() <= 0 {
		t.Fatalf("fold badge did not reopen section %+v", s.preview.folds)
	}
	if err := d.EditRange(0, 0, "写"); err != nil {
		t.Fatal(err)
	}
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	clickID(t, driver, outlineRecentID)
	clickID(t, driver, outlineRecentRows.At(0))
	if d.Editor.Caret() != 1 {
		t.Fatalf("history button landed at %d", d.Editor.Caret())
	}
	if editorcore.ReadingMinutes(400, 230) != 2 || editorcore.ReadingMinutes(401, 0) != 2 || editorcore.ReadingMinutes(0, 230) != 1 {
		t.Fatal("bilingual reading speed")
	}
}
