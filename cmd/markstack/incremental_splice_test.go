package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/editorcore"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

func TestH78LocalLinkSplicePreservesSuffixOffsets(t *testing.T) {
	var links workspace.LinkIndex
	before := "[one](a.md)\nplain\n[two](b.md)\n"
	links.Update(before)
	after := strings.Replace(before, "plain", "changed", 1)
	if !links.SpliceBlockLinks(before, after, 12, 17, 2) {
		t.Fatal("expected block splice")
	}
	if got := links.At(strings.Index(after, "[two]")); got == "" {
		t.Fatal("suffix link lost")
	}
	if links.SpliceBlockLinks(before, after, 12, 17, 2) {
		t.Fatal("stale source reused")
	}
}

func TestH79OutlineShiftAfterNonHeadingEdit(t *testing.T) {
	var panel outlinePanel
	panel.Source = "text\n# One\nbody\n# Two\n"
	panel.Entries = []markdownview.Entry{{Title: "One", Start: 5, End: 11, Rune: 5}, {Title: "Two", Start: 17, End: 23, Rune: 17}}

	if !panel.ApplyTypingShift("text\n# One\nbody\n# Two\n", "long text\n# One\nbody\n# Two\n", 0, 0, false) {
		t.Fatal("expected shift")
	}
	if panel.Entries[0].Start != 10 || panel.Entries[1].Start != 22 {
		t.Fatalf("unexpected shifted entries: %+v", panel.Entries)
	}
	if !panel.ApplyTypingShift("long text\n# One\nbody\n# Two\n", "long text\n# One\nbodyyy\n# Two\n", 18, 18, false) {
		t.Fatal("expected in-body shift")
	}
	if panel.Entries[1].Start != 24 || panel.Entries[1].End != 30 {
		t.Fatalf("suffix shift wrong: %+v %v", panel.Entries, panel.Entries[1].End)
	}
	// Heading edits and structure-changing edits must fall back to a full reindex.
	if panel.ApplyTypingShift(panel.Source, panel.Source+"x", 5, 5, true) {
		t.Fatal("heading edit used the shift fast path")
	}
	end := len(panel.Source)
	if panel.ApplyTypingShift(panel.Source, panel.Source+"\n\n", end, end, false) {
		t.Fatal("line-structure edit used the shift fast path")
	}
	panel.Source = "text\n# One\n"
	panel.Entries = []markdownview.Entry{{Title: "One", Start: 5, End: 11, Rune: 5}}

	for _, marker := range []string{"#", "1.", ">", "-", "|"} {
		if panel.ApplyTypingShift(panel.Source, marker+panel.Source, 0, 0, false) {
			t.Fatalf("block marker %q used the shift fast path", marker)
		}
	}
}

func TestH78ThresholdIs32KiB(t *testing.T) {
	if editorcore.LocalIncrementalThreshold != 32<<10 {
		t.Fatalf("threshold=%d", editorcore.LocalIncrementalThreshold)
	}
}

func TestH78RenderedStyledParagraphIncrementalSplice(t *testing.T) {
	filler := strings.Repeat("填充段落，风景如画，城市在暮色里安静下来。\n\n", (100<<10)/60)
	source := "# 标题甲\n\n开头 **粗体** 与 *斜体*、`code()`、[前文](a.md)、$a+b$ 结尾\n\n## 标题乙\n\n$$x^2+y^2=z^2$$\n\n末尾 [后文](after.md)\n\n" + filler

	s, driver := testDriver(t)
	defer s.shutdownBackground()
	d := s.session.Current()
	d.ResetCleanContent("h78.md", source)
	s.mode = renderedMode
	s.resetDocumentView()
	if err := driver.Resize(1200, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if !s.rich.active {
		t.Fatal("styled paragraph did not activate")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	s.outlinePanel.index(d.ID, d.Text())
	beforeHeading := &s.parsed.Blocks[2]
	formulas := 0
	for _, scene := range s.preview.formulas {
		if scene != nil {
			formulas++
		}
	}
	if formulas == 0 {
		t.Fatal("fixture lost inline formula")
	}
	var last *markdown.Block
	typed := ""
	for _, part := range []string{"新", "增", "文"} {
		typed += part
		if err := driver.Type(part); err != nil {
			t.Fatal(err)
		}
		final := d.Text()
		if s.preview.source != final {
			t.Fatalf("preview source stale after %q", part)
		}
		if s.preview.sourceSnapshot == nil || !s.preview.sourceSnapshot.Local {
			t.Fatalf("styled block %q did not use the local snapshot", part)
		}
		if &s.parsed.Blocks[2] != beforeHeading || s.parsed.Blocks[2].Start != strings.Index(final, "## 标题乙") {
			t.Fatalf("untouched heading block moved or rebuilt after %q", part)
		}
		// The outline is shifted during typing, before the next paint reindexes.
		if s.outlinePanel.Source != final {
			t.Fatalf("outline not shifted in place after %q", part)
		}
		if s.localLinks.At(strings.Index(final, "[后文]")) != "after.md" {
			t.Fatalf("suffix link offset lost after %q", part)
		}
		if last != nil && &s.parsed.Blocks[1] != last {
			t.Fatalf("edited block pointer changed after %q", part)
		}
		if plain := markdownview.Plain(&s.parsed, 1); strings.Contains(plain, "**") ||
			strings.Count(plain, "开头") != 1 || strings.Count(plain, "结尾") != 1 ||
			!strings.HasSuffix(plain, "结尾"+typed) {
			t.Fatalf("styled spans corrupted after %q: %q", part, plain)
		}
		live := 0
		for _, scene := range s.preview.formulas {
			if scene != nil {
				live++
			}
		}
		if live != formulas {
			t.Fatalf("formula binding drifted after %q: %d/%d", part, live, formulas)
		}
		last = &s.parsed.Blocks[1]
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if s.preview.source != d.Text() {
			t.Fatalf("paint dropped the local projection after %q", part)
		}
	}
	final := d.Text()
	if !strings.Contains(final, "**粗体**") || !strings.Contains(final, "$a+b$") {
		t.Fatalf("edit destroyed inline source: %q", final)
	}
	// Stats must match a fresh whole-document computation.
	var fresh editorcore.DocumentStats
	fresh.Update(final)
	if fresh.Characters != s.stats.Characters || fresh.Lines != s.stats.Lines || fresh.Cjk != s.stats.Cjk || fresh.WordCount != s.stats.WordCount {
		t.Fatalf("stats drift: incremental=%+v fresh=%+v", s.stats, fresh)
	}
	if s.outlinePanel.Entries[1].Start != strings.Index(final, "## 标题乙") {
		t.Fatalf("outline anchor drift: %+v", s.outlinePanel.Entries)
	}
}

func TestH78StyledSpanCountChangeRebuildsBlockAndRebindsFormulas(t *testing.T) {
	filler := strings.Repeat("填充段落，风景如画，城市在暮色里安静下来。\n\n", (100<<10)/60)
	source := "# 标题甲\n\n**粗体** _字_ 尾 $a+b$\n\n中间 $c+d$ 段落\n\n## 标题乙\n\n$$x^2+y^2=z^2$$\n\n末尾 [后文](after.md)\n\n" + filler

	s, driver := testDriver(t)
	defer s.shutdownBackground()
	d := s.session.Current()
	d.ResetCleanContent("h78-span.md", source)
	s.mode = renderedMode
	s.resetDocumentView()
	if err := driver.Resize(1200, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if !s.rich.active {
		t.Fatal("styled paragraph did not activate")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(s.parsed.Blocks) < 6 {
		t.Fatalf("unexpected block count: %d", len(s.parsed.Blocks))
	}
	editedSpans := s.parsed.Spans(&s.parsed.Blocks[1])
	if len(editedSpans) != 4 {
		t.Fatalf("fixture spans=%d", len(editedSpans))
	}
	if len(s.preview.formulas) != 2 {
		t.Fatalf("fixture formulas=%d", len(s.preview.formulas))
	}
	blockPointers := make([]*markdown.Block, len(s.parsed.Blocks))
	for i := range s.parsed.Blocks {
		blockPointers[i] = &s.parsed.Blocks[i]
	}
	beforeTopLater := s.preview.blocks[2].top
	beforeHeight := s.preview.blocks[1].height
	laterSpansBefore := s.parsed.Spans(&s.parsed.Blocks[2])
	if len(laterSpansBefore) != 1 || len(s.preview.formulas[&laterSpansBefore[0]]) == 0 {
		t.Fatal("fixture lost later formula")
	}
	if err := driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if err := driver.Key(gfx.KeyRight, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	final := d.Text()
	want := strings.Replace(source, "\n\n**粗体** _字_ 尾 $a+b$\n\n", "\n\n**粗体**_字_ 尾 $a+b$\n\n", 1)
	if final != want {
		t.Fatalf("source write-back mismatch:\n got %q\nwant %q", final[:80], want[:80])
	}
	if s.preview.source != final {
		t.Fatal("preview source diverged")
	}
	if s.preview.sourceSnapshot == nil || !s.preview.sourceSnapshot.Local {
		t.Fatal("span-count edit did not stay on the local snapshot path")
	}
	for i := range blockPointers {
		if &s.parsed.Blocks[i] != blockPointers[i] {
			t.Fatalf("block %d pointer changed during rebuild", i)
		}
	}
	rebuilt := s.parsed.Spans(&s.parsed.Blocks[1])
	if len(rebuilt) != 3 || rebuilt[0].Text != "粗体" || rebuilt[1].Text != "字" || !strings.Contains(rebuilt[2].Text, "$a+b$") {
		t.Fatalf("unexpected rebuilt spans: %+v", rebuilt)
	}
	if len(s.preview.formulas[&rebuilt[2]]) == 0 {
		t.Fatal("edited block formula not rebound to rebuilt span")
	}
	laterSpans := s.parsed.Spans(&s.parsed.Blocks[2])
	if len(laterSpans) != 1 || len(s.preview.formulas[&laterSpans[0]]) == 0 {
		t.Fatal("later block formula lost after rebuild")
	}
	if _, stale := s.preview.formulas[&laterSpansBefore[0]]; stale && &laterSpansBefore[0] != &laterSpans[0] {
		t.Fatal("stale formula pointer remained in map")
	}
	if len(s.preview.formulas) != 2 {
		t.Fatalf("formula count drifted: %d", len(s.preview.formulas))
	}
	live := make(map[*markdown.Span]bool)
	for i := range s.parsed.Blocks {
		b := &s.parsed.Blocks[i]
		for j := range s.parsed.Spans(b) {
			sp := &s.parsed.Spans(b)[j]
			live[sp] = true
		}
	}
	for key := range s.preview.formulas {
		if !live[key] {
			t.Fatal("formula map holds pointer outside current document spans")
		}
	}
	if s.parsed.Blocks[2].Start != strings.Index(final, "中间 $c+d$ 段落") {
		t.Fatalf("later block offset drift: %d", s.parsed.Blocks[2].Start)
	}
	if s.parsed.Blocks[3].Start != strings.Index(final, "## 标题乙") {
		t.Fatalf("suffix block offset drift: %d", s.parsed.Blocks[3].Start)
	}
	if s.localLinks.At(strings.Index(final, "[后文]")) != "after.md" {
		t.Fatal("suffix link offset lost")
	}
	dh := s.preview.blocks[1].height - beforeHeight
	if s.preview.blocks[2].top-beforeTopLater != dh {
		t.Fatalf("later block layout not shifted by block height delta: got %v want %v", s.preview.blocks[2].top-beforeTopLater, dh)
	}
}

func TestH79BOMCRLFPreservedAcrossLocalSplice(t *testing.T) {
	body := "# 标题\r\n\r\n开头 **粗体** 与 $a+b$ 结尾\r\n\r\n# 后文\r\n\r\n" + strings.Repeat("段落文字\r\n\r\n", (40<<10)/12)
	source := "\xef\xbb\xbf" + body
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	d := s.session.Current()
	d.ResetCleanContent("h79.md", source)
	s.mode = renderedMode
	s.resetDocumentView()
	if err := driver.Resize(1200, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("写"); err != nil {
		t.Fatal(err)
	}
	final := d.Text()
	if !strings.HasPrefix(final, "\xef\xbb\xbf") {
		t.Fatal("BOM lost")
	}
	if strings.Count(final, "\r\n") != strings.Count(source, "\r\n") || strings.Contains(strings.ReplaceAll(final, "\r\n", ""), "\n") {
		t.Fatal("CRLF damaged")
	}
	if s.preview.source != final {
		t.Fatal("preview source diverged")
	}
}
