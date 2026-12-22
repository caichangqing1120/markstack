package main

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestExperienceOutlineFoldRetainsIMEGeometry(t *testing.T) {
	s, driver := testDriver(t)
	d := s.session.Current()
	src := "# 上方\r\n\r\n" + strings.Repeat("正文\r\n\r\n", 70) + "# 下方\r\n\r\n输入"
	d.ResetCleanContent("上下.md", src)
	s.mode = splitMode
	s.resetDocumentView()
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	if !toggleSectionFold(s, 0) {
		t.Fatal("initial fold")
	}
	if err := driver.Resize(1024, 640); err != nil {
		t.Fatal(err)
	}
	before, ok := s.source.YAtOffset(len(src))
	if !ok || s.source.MaxScrollY() != 0 {
		t.Fatal("initial geometry")
	}
	d.Editor.SetMarkedText("pin", text.Range{Start: 3, End: 3})
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	during, ok := s.source.YAtOffset(len(src))
	if !ok || s.source.MaxScrollY() != 0 || during-before > 20 || before-during > 20 {
		t.Errorf("fold lost during IME: y %v to %v scroll %v", before, during, s.source.MaxScrollY())
	}
	d.Editor.CancelComposition()
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if d.Text() != src || !m3HasHit(driver, sourceFoldBadges.At(0)) {
		t.Fatal("canceled IME altered session")
	}
}

func TestExperienceEditTrailJournalExpiry(t *testing.T) {
	s := newModel()
	d := s.session.Current()
	d.ResetCleanContent("长文.md", "# 隐藏\n\n第一段\n\n# 正文\n\n最后")
	s.resetDocumentView()
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	if !toggleSectionFold(s, 0) {
		t.Fatal("initial fold")
	}
	for range text.EditJournalLimit + 10 {
		d.Editor.Insert("改")
	}
	d.Editor.MoveTo(0, false)
	view := syncLongDocument(s)
	if len(view.position.Edits) != 0 || len(view.position.Folded) != 1 || view.position.Folded[0] != 0 {
		t.Errorf("expired journal invented stops or lost folds %+v", view.position)
	}
}

func TestExperienceEditTrailExplicitWorkspaceTarget(t *testing.T) {
	s, driver := testDriver(t)
	dir := canonicalTestDir(t)
	path := filepath.Join(dir, "目标.md")
	src := "# 新段落\n\n目标词\n\n" + strings.Repeat("内容\n\n", 120) + "# 旧段落\n\n词"
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	s.session.Root = dir
	if !s.openFile(path) {
		t.Fatal(s.message)
	}
	s.mode = editMode
	if err := driver.Resize(1200, 768); err != nil {
		t.Fatal(err)
	}
	d := s.session.Current()
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	s.source.SetScrollY(s.source.MaxScrollY())
	if !s.session.RequestClose(s.session.Active) {
		t.Fatal("close")
	}
	s.resetDocumentView()
	at := strings.Index(src, "目标词")
	s.openWorkspaceResult(workspace.SearchHit{Path: path, ByteOffset: at, MatchBytes: len("目标词"), Fingerprint: sha256.Sum256([]byte(src))})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	d = s.session.Current()
	if sel := d.Editor.Selection(); d.Editor.ByteOffset(sel.Start) != at || d.Editor.ByteOffset(sel.End) != at+len("目标词") || s.source.ScrollY() > 120 {
		t.Fatalf("reopen overrode explicit jump selection=%v scroll=%v", sel, s.source.ScrollY())
	}
}

func TestExperienceOutlineFoldCommitsDraftAndActs(t *testing.T) {
	s, driver := testDriver(t)
	d := s.session.Current()
	src := "# 代码\n\n" + "```go\nbody\n```\n\n# 目标\n\n内容"
	d.ResetCleanContent("代码.md", src)
	s.resetDocumentView()
	s.mode = renderedMode
	if err := driver.Resize(920, 680); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	s.codeBlock.input.Insert("新")
	if !toggleSectionFold(s, 1) || !strings.Contains(d.Text(), "新") {
		t.Fatal("first click swallowed while flushing the draft")
	}
	s.codeBlock.input.Insert("另")
	offset := strings.Index(d.Text(), "内容")
	if !revealExperienceOffset(s, offset) || !s.rich.active || s.rich.input.String() != "内容" {
		t.Fatal("draft moved target or required a second click")
	}
}

func TestExperienceEditTrailAvoidsPerEditDigest(t *testing.T) {
	s := newModel()
	d := s.session.Current()
	d.ResetCleanContent("长文.md", strings.Repeat("第一段\n", 100000))
	s.resetDocumentView()
	d.Editor.Insert("更改")
	view := syncLongDocument(s)
	if view.position.Digest != "" {
		t.Fatal("computed the digest synchronously during input")
	}
	store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	if err := s.enableSessionManifest(store, true); err != nil {
		t.Fatal(err)
	}
	d.Editor.Insert("再")
	s.scheduleSessionManifest()
	if view.position.Digest != "" {
		t.Fatal("scheduling computed the digest on the UI thread")
	}
	if err := s.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || len(got.Tabs) != 1 || got.Tabs[0].View == nil || got.Tabs[0].View.Digest != viewDigest(d.Text()) {
		t.Fatal("writer did not fingerprint saved source", err)
	}
}

func TestExperienceEditTrailPrivateHeading(t *testing.T) {
	src := "# 绝密\n\n正文"
	path := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	var previous string
	for range 2 {
		store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
		s := newModel()
		if err := s.enableSessionManifest(store, true); err != nil {
			t.Fatal(err)
		}
		if !s.openFile(path) {
			t.Fatal(s.message)
		}
		d := s.session.Current()
		d.Editor.MoveTo(d.Editor.RuneCount(), false)
		if err := s.stopSessionManifest(); err != nil {
			t.Fatal(err)
		}
		m, err := store.Load()
		if err != nil || len(m.Tabs) != 1 || m.Tabs[0].View == nil {
			t.Fatal(err)
		}
		heading := m.Tabs[0].View.Heading
		if heading == "" || heading == previous || heading == viewDigest("绝密") {
			t.Fatal("heading fingerprint is predictable across devices")
		}
		previous = heading
		if err := os.WriteFile(store.Path+".view-key", []byte("invalid"), 0600); err != nil {
			t.Fatal(err)
		}
		restarted := newModel()
		if err := restarted.enableSessionManifest(store, true); err != nil {
			t.Fatal(err)
		}
		if restarted.session.Current().Editor.Caret() != d.Editor.Caret() {
			t.Fatal("damaged heading key must not break exact restore")
		}
		if err := restarted.stopSessionManifest(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExperienceOutlineFoldAllowsLocalParagraphUpdate(t *testing.T) {
	s, driver := testDriver(t)
	d := s.session.Current()
	src := "# 第一节\n\n起始段落\n\n# 隐藏节\n\n" + strings.Repeat("隐藏段落\n\n", 450) + "# 下一节\n\n结束"
	d.ResetCleanContent("示例.md", src)
	s.resetDocumentView()
	s.mode = renderedMode
	s.panes.Outline = true
	if err := driver.Resize(1100, 690); err != nil {
		t.Fatal(err)
	}
	if !toggleSectionFold(s, 1) {
		t.Fatal("initial fold")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	before := &s.outlinePanel.Entries[1]
	if err := driver.Type("字"); err != nil {
		t.Fatal(err)
	}
	if s.rich.commandSnapshot == nil || !s.rich.commandSnapshot.Local {
		t.Fatal("expected local paragraph patch")
	}
	if &s.outlinePanel.Entries[1] != before || s.outlinePanel.Entries[1].Start != strings.Index(d.Text(), "# 隐藏") || !s.preview.blocks[3].folded {
		t.Fatal("visible paragraph edit rebuilt or mispositioned outline")
	}
}

func TestExperienceOutlineFoldCommitAndPreeditInOneFrame(t *testing.T) {
	s, driver := testDriver(t)
	d := s.session.Current()
	src := "# 上一节\n\n隐藏段\n\n# 输入\n\n末段"
	d.ResetCleanContent("组合输入.md", src)
	s.mode, s.panes.Outline = editMode, true
	s.resetDocumentView()
	d.Editor.MoveTo(d.Editor.RuneCount(), false)
	if !toggleSectionFold(s, 0) {
		t.Fatal("initial fold")
	}
	if err := driver.Resize(1100, 690); err != nil {
		t.Fatal(err)
	}
	d.Editor.Insert("한")
	d.Editor.SetMarkedText("글", text.Range{Start: 1, End: 1})
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	v := syncLongDocument(s)
	if v.source != src+"한" || s.outlinePanel.Source != v.source || len(v.position.Edits) != 1 || v.position.Edits[0] != len(src+"한") {
		t.Fatalf("committed text=%q, panel=%q edits=%v", v.source, s.outlinePanel.Source, v.position.Edits)
	}
	d.Editor.CancelComposition()
	if syncLongDocument(s).source != src+"한" || len(v.position.Edits) != 1 || v.position.Edits[0] != len(src+"한") {
		t.Fatalf("canceling preedit changed stops=%v", v.position.Edits)
	}
	d.Editor.SetMarkedText("다", text.Range{Start: 1, End: 1})
	syncLongDocument(s)
	d.Editor.Unmark()
	if syncLongDocument(s).source != src+"한다" || len(v.position.Edits) != 1 || v.position.Edits[0] != len(src+"한다") {
		t.Fatalf("unmark lost first commit=%v", v.position.Edits)
	}
}

func TestExperienceOutlineFoldSourceReuse(t *testing.T) {
	for _, mode := range []viewMode{editMode, splitMode} {
		s, driver := testDriver(t)
		d := s.session.Current()
		src := "# 第一节\n\n起始段落\n\n# 隐藏节\n\n" + strings.Repeat("隐藏段落\n\n", 450) + "# 下一节\n\n结束"
		d.ResetCleanContent("示例.md", src)
		s.mode, s.panes.Outline = mode, false
		s.resetDocumentView()
		d.Editor.MoveTo(d.Editor.RuneIndex(strings.Index(src, "始段")), false)
		if !toggleSectionFold(s, 1) {
			t.Fatal("initial fold")
		}
		if err := driver.Resize(1100, 690); err != nil {
			t.Fatal(err)
		}
		before := &s.outlinePanel.Entries[1]
		d.Editor.Insert("字")
		s.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		captureLongDocument(s, d)
		if &s.outlinePanel.Entries[1] != before || s.outlinePanel.Entries[1].Start != strings.Index(d.Text(), "# 隐藏") || len(s.preview.folds) != 1 || s.preview.folds[0].End != strings.Index(d.Text(), "# 下一") {
			t.Errorf("mode %s: rebuilt or stale outline", mode)
		}
		d.Editor.MoveTo(d.Editor.RuneIndex(strings.Index(d.Text(), "起字")), false)
		d.Editor.Insert("## ")
		s.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if len(s.outlinePanel.Entries) != 4 || s.outlinePanel.Entries[1].Title != "起字始段落" {
			t.Fatalf("mode %s: stale after syntax edit %+v", mode, s.outlinePanel.Entries)
		}
	}
}

func TestExperienceOutlineFoldTypingInListsAndQuotes(t *testing.T) {
	for _, prefix := range []string{"", "- ", "* ", "+ ", "1. ", "21) ", "> ", " > - ", "- [ ] "} {
		t.Run(prefix+"body", func(t *testing.T) {
			s := newModel()
			d := s.session.Current()
			src := "# 正文\n\n" + prefix + "内容\n\n# 隐藏节\n\n示例\n"
			d.ResetCleanContent("长文.md", src)
			s.mode = editMode
			s.resetDocumentView()
			d.Editor.MoveTo(d.Editor.RuneIndex(strings.Index(src, "内容")+len("内容")), false)
			if !toggleSectionFold(s, 1) {
				t.Fatal("initial fold")
			}
			before := &s.outlinePanel.Entries[1]
			for _, value := range []string{"词", "，", "短句。", "下一句"} {
				d.Editor.Insert(value)
				prepareDocumentFolds(s)
				if &s.outlinePanel.Entries[1] != before || s.outlinePanel.Entries[1].Start != strings.Index(d.Text(), "# 隐藏") || len(s.preview.folds) != 1 {
					t.Fatalf("rebuilt or stale outline after inserting %q", value)
				}
			}
		})
	}
}

func TestExperienceSplitModeReusesPlainParagraph(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	d := s.session.Current()
	src := "# 章节\n\n开篇文字\n\n# 余文\n\n" + strings.Repeat("风景如画，城市在暮色里静下来。\n\n", 7000)
	d.ResetCleanContent("长文.md", src)
	s.mode = splitMode
	s.resetDocumentView()
	d.Editor.MoveTo(d.Editor.RuneIndex(strings.Index(src, "文字")), false)
	if !toggleSectionFold(s, 1) {
		t.Fatal("fold")
	}
	if err := driver.Resize(1100, 690); err != nil {
		t.Fatal(err)
	}
	before := &s.parsed.Blocks[1]
	var firstEdit *markdownedit.Block
	for i, part := range []string{"新增", "，", "这里"} {
		if err := driver.Type(part); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if s.preview.sourceSnapshot == nil || !s.preview.sourceSnapshot.Local || &s.parsed.Blocks[1] != before || s.preview.source != d.Text() || s.parsed.Blocks[2].Start != strings.Index(d.Text(), "# 余文") || !s.preview.blocks[3].folded {
			t.Errorf("unexpected rebuild or stale preview %q %+v", part, s.parsed.Blocks[1])
		}
		if i == 0 {
			firstEdit = &s.preview.sourceBlocks[0]
		} else if i == 2 && firstEdit != &s.preview.sourceBlocks[0] {
			t.Error("split typing did not reuse the retired projection")
		}
	}
	if got := markdownview.Plain(&s.parsed, 1); got != "开篇新增，这里文字" {
		t.Errorf("preview text %q", got)
	}
	d.Editor.BreakUndoGroup()
	d.Editor.Insert("句")
	refresh := func() {
		t.Helper()
		s.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if s.preview.source != d.Text() || len(s.preview.folds) != 1 {
			t.Fatal("preview source or fold out of sync")
		}
	}
	refresh()
	if !d.Editor.Undo() {
		t.Fatal("undo")
	}
	refresh()
	if got := markdownview.Plain(&s.parsed, 1); got != "开篇新增，这里文字" {
		t.Fatal(got)
	}
	if !d.Editor.Redo() {
		t.Fatal("redo")
	}
	refresh()
	if got := markdownview.Plain(&s.parsed, 1); got != "开篇新增，这里句文字" {
		t.Fatal(got)
	}
	s.mode = readMode
	refresh()
	if s.preview.sourceSnapshot != nil {
		t.Fatal("retained split snapshot while reading")
	}
	s.mode = splitMode
	refresh()
	d.Editor.Insert("\n\n## 新标题\n\n")
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if markdownview.Plain(&s.parsed, 2) != "新标题" || !s.preview.blocks[5].folded {
		t.Error("structure change not reflected")
	}
}
