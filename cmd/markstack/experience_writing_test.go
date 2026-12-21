package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
	"markstack/internal/typolint"
)

func TestExperienceSentence(t *testing.T) {
	s := "首句。“Go 1.26 works!”下一句。"
	a, b := sentenceRange(s, strings.Index(s, "works"))
	if s[a:b] != "“Go 1.26 works!”" {
		t.Fatalf("focused %q", s[a:b])
	}
}

func TestExperienceSentenceSourceSecondChineseLine(t *testing.T) {
	state, d := testDriver(t)
	doc := state.session.Current()
	first := "第一行有很多中文。"
	line := "上句。当前句。下句。"
	doc.Replace(first + "\r\n" + line + "\r\n")
	doc.Editor.MoveTo(doc.Editor.RuneIndex(strings.Index(doc.Text(), "前句")), false)
	state.writing.sentence = true
	state.invalidator.Invalidate()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	_, palette := state.look()
	frame := d.Snapshot()
	for _, label := range frame.Texts {
		if label.Value != line {
			continue
		}
		var highlighted strings.Builder
		offset := 0
		for _, run := range frame.TextRuns(label) {
			end := offset + int(run.Bytes)
			if run.Color == palette.ink {
				highlighted.WriteString(line[offset:end])
			}
			offset = end
		}
		if offset != len(line) || highlighted.String() != "当前句。" {
			t.Fatalf("highlighted %q in %q", highlighted.String(), line)
		}
		return
	}
	t.Fatal("missing second Chinese source line")
}

func TestExperienceProofreading(t *testing.T) {
	s := "错词,示例。\r\n\r\n`错词` $错词$ [错词](x) <span>错词</span>\r\n\r\n~~~\r\n错词\r\n~~~"
	findings := typolint.Findings(s, []typolint.Term{{Original: "错词", Replacement: "正词"}})
	if len(findings) != 2 || findings[0].Replacement != "正词" || findings[1].Replacement != "，" {
		t.Fatalf("findings=%+v", findings)
	}
}

func TestExperienceProofreadingProtectsOnlyTechnicalRanges(t *testing.T) {
	for _, fragment := range []string{
		"`错词`", "$错词$", "[错词](错词.md)", "![错词](错词.png)", "[[错词]]",
		"<u>错词</u>", "<mark>错词</mark>", "<span>错词</span>",
		"<span data-name='错词 > 标记'>错词<em>错词</em></span>",
		"<!-- 错词 -->", "<br title='错词'>",
	} {
		source := "错词 " + fragment + " 错词"
		got := typolint.Findings(source, []typolint.Term{{Original: "错词", Replacement: "正词"}})
		if len(got) != 2 || got[0].Start != 0 || got[1].Start != strings.LastIndex(source, "错词") {
			t.Errorf("source %q findings=%+v", source, got)
		}
	}
}

func TestExperienceProofreadingTagLikeTextAndUnclosedHTML(t *testing.T) {
	for _, fragment := range []string{
		"`<div>` <span>错词</span>", "List<T> <span>错词</span>",
		"<https://example.invalid> <span>错词</span>", "$<div>$ <span>错词</span>",
		"<span title='错词'>", "<em title='错词'></b>", "<span>`</span>` 错词</span>",
	} {
		source := "前文 " + fragment + " 错词 中文Go"
		got := typolint.Findings(source, []typolint.Term{{Original: "错词", Replacement: "正词"}})
		if len(got) != 1 || got[0].Start != strings.LastIndex(source, "错词") {
			t.Errorf("source %q findings=%+v", source, got)
		}
		if lint := typolint.LintProse(source); !strings.HasSuffix(lint.FixedText, "错词 中文 Go") {
			t.Errorf("missing spacing after %q: %q", fragment, lint.FixedText)
		}
	}
}

func TestExperienceProofreadingApplyBeforeLocate(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "开头,示例\n", false, 1000)
	clickID(t, d, renderedRows.At(0))
	state.message = ""
	runWritingProof(state, true)
	if state.message != "" || state.session.Current().Text() != "开头,示例\r\n" {
		t.Fatalf("missing suggestion: %q %q", state.session.Current().Text(), state.message)
	}
}

func TestExperienceProofreadingTableHTMLIsCellLocal(t *testing.T) {
	source := "| 文本 | 文本 |\n|---|---|\n| <span>错词 | 错词</span> |\n| <span>错词</span> | `<div>` 错词 |\n"
	got := typolint.Findings(source, []typolint.Term{{Original: "错词", Replacement: "正词"}})
	if len(got) != 3 || got[0].Start != strings.Index(source, "错词") || got[2].Start != strings.LastIndex(source, "错词") {
		t.Fatalf("table ranges %+v", got)
	}
}

func TestExperienceProofreadingTypographyAcrossStylesAndTables(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"中文**Go**语言", "中文 **Go** 语言"},
		{"**中文**Go语言", "**中文** Go 语言"},
		{"中文[Go](foo.md)语言", "中文 [Go](foo.md) 语言"},
		{"中文`Go`语言", "中文 `Go` 语言"},
		{"段落,示例 <span>HTML,中文</span> 中文Go", "段落，示例 <span>HTML,中文</span> 中文 Go"},
		{"| 标题Go | 代码 |\r\n|---|---|\n| 值,示例 | `代码Go` |\r\n", "| 标题 Go | 代码 |\r\n|---|---|\n| 值，示例 | `代码Go` |\r\n"},
	} {
		got := typolint.LintProse(tc.source)
		if got.FixedText != tc.want || !got.Changed || len(got.Issues) == 0 {
			t.Errorf("source %q got %q want %q", tc.source, got.FixedText, tc.want)
		}
		if again := typolint.LintProse(got.FixedText); again.Changed {
			t.Errorf("second pass changed %q to %q", got.FixedText, again.FixedText)
		}
	}
}

func TestExperienceProofreadingChangedDictionary(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	t.Setenv("MARKSTACK_SETTINGS_PATH", settings)
	state, d, _, _ := renderedSourceCollisionFixture(t, "原名示例\n", false, 1000)
	clickID(t, d, renderedRows.At(0))
	dir := filepath.Join(filepath.Dir(settings), "writing")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	dict := filepath.Join(dir, writingDictionaryName)
	if err := os.WriteFile(dict, []byte("原名 => 正名\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runWritingProof(state, false)
	if !strings.Contains(state.message, "正名") {
		t.Fatal(state.message)
	}
	if err := os.WriteFile(dict, []byte("原名 => 新名\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runWritingProof(state, true)
	if state.writing.proof.id != 0 || state.session.Current().Text() != "原名示例\r\n" || state.message == "" || strings.Contains(state.message, "正名") {
		t.Fatalf("stale suggestion remains: %q %q", state.session.Current().Text(), state.message)
	}
}

func TestExperiencePastePlainShortcut(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "原文\n", false, 1000)
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	old := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = old })
	readNativeClipboardHTML = func() string { t.Fatal("plain paste read HTML"); return "" }
	want := "# ==重点== | **文字**"
	d.SetClipboard(want)
	m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'v')
	projection := markdownedit.ParseProjection([]byte(state.session.Current().Text()))
	if len(projection.Blocks) != 1 || projection.Blocks[0].Kind != markdownedit.Paragraph || projection.Blocks[0].Visible != want || len(projection.Inlines) != 0 {
		t.Fatalf("plain paste introduced syntax %q", state.session.Current().Text())
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if state.session.Current().Text() != "原文\r\n" {
		t.Fatal("plain paste undo failed")
	}
}

func TestExperiencePasteRemoteImageRequiresExplicitMarkdown(t *testing.T) {
	old := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = old })
	const imageURL = "https://example.invalid/picture.png"
	readNativeClipboardHTML = func() string {
		return "<p><b>标题</b><img src='" + imageURL + "' alt='图片'></p>"
	}
	for _, explicit := range []bool{false, true} {
		state, d, _, _ := renderedSourceCollisionFixture(t, "前文\n", false, 1000)
		clickID(t, d, renderedRows.At(0))
		if err := d.SelectText(2, 2); err != nil {
			t.Fatal(err)
		}
		d.SetClipboard("标题图片")
		if explicit {
			state.pasteClipboardAsMarkdown()
		} else if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "标题图片"}); err != nil {
			t.Fatal(err)
		}
		state.syncRendered(state.session.Current())
		got := state.session.Current().Text()
		if !strings.Contains(got, "图片") || strings.Contains(got, imageURL) != explicit {
			t.Errorf("explicit=%v got %q (%s)", explicit, got, state.message)
		}
	}
}

func TestExperiencePasteMarkdownKeepsSelectedLinkLabel(t *testing.T) {
	old := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = old })
	reads := 0
	readNativeClipboardHTML = func() string {
		reads++
		return ""
	}
	state, d, _, _ := renderedSourceCollisionFixture(t, "选中词\n", false, 1000)
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(0, 3); err != nil {
		t.Fatal(err)
	}
	d.SetClipboard("https://example.invalid")
	state.pasteClipboardAsMarkdown()
	if got := state.session.Current().Text(); got != "[选中词](https://example.invalid)\r\n" || reads != 1 {
		t.Fatalf("paste label = %q HTML reads = %d", got, reads)
	}
}

func TestExperienceProofreadingMenuAndDictionary(t *testing.T) {
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(t.TempDir(), "settings.json"))
	state, d, original, _ := renderedSourceCollisionFixture(t, "旧称,示例。\n", false, 1000)
	clickID(t, d, renderedRows.At(0))
	openRenderedContextForTest(t, state, d, richInputID)
	clickID(t, d, renderedContextItems.At(renderedContextDictionary))
	dict := state.session.Current()
	if filepath.Base(dict.Path) != writingDictionaryName {
		t.Fatalf("dictionary did not open: %s", state.message)
	}
	dict.Replace("旧称 => 新称\n")
	m1Shortcut(t, d, primaryModifier(), 's')
	if !state.openFile(original) {
		t.Fatal(state.message)
	}
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedRows.At(0))
	openRenderedContextForTest(t, state, d, richInputID)
	clickID(t, d, renderedContextItems.At(renderedContextProof))
	if !strings.Contains(state.message, "新称") || state.session.Current().Text() != "旧称,示例。\r\n" {
		t.Fatalf("locate %q %q", state.session.Current().Text(), state.message)
	}
	openRenderedContextForTest(t, state, d, richInputID)
	clickID(t, d, renderedContextItems.At(renderedContextProofApply))
	if state.session.Current().Text() != "新称,示例。\r\n" {
		t.Fatalf("apply %q %q", state.session.Current().Text(), state.message)
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if state.session.Current().Text() != "旧称,示例。\r\n" {
		t.Fatal("replacement undo failed")
	}
}

func TestExperiencePasteMenu(t *testing.T) {
	old := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = old })
	for _, tc := range []struct {
		action int
		want   string
	}{{renderedContextPasteSafe, "前**重点**后\r\n"}, {renderedContextPasteMatch, "前重点后\r\n"}, {renderedContextPastePlain, "前剪贴板后\r\n"}} {
		state, d, _, _ := renderedSourceCollisionFixture(t, "前原词后\n", false, 1000)
		clickID(t, d, renderedRows.At(0))
		if err := d.SelectText(1, 3); err != nil {
			t.Fatal(err)
		}
		readNativeClipboardHTML = func() string { return "<b>重点</b><script>alert(1)</script>" }
		d.SetClipboard("剪贴板")
		openRenderedContextForTest(t, state, d, richInputID)
		clickID(t, d, renderedContextItems.At(tc.action))
		if got := state.session.Current().Text(); got != tc.want {
			t.Fatalf("action %d: %q", tc.action, got)
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if state.session.Current().Text() != "前原词后\r\n" {
			t.Fatal("paste undo failed")
		}
	}
}

func TestExperienceSentenceMenuPreservesTextAndSelection(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "第一句。第二句！Third sentence.\n", false, 740)
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(4, 6); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	openRenderedContextForTest(t, state, d, richInputID)
	clickID(t, d, renderedContextItems.At(renderedContextSentence))
	if !state.writing.sentence || state.rich.input.Selection().Start != 4 || state.rich.input.Selection().End != 6 || state.session.Current().Text() != before {
		t.Fatal("sentence focus changed original selection or source")
	}
	if err := d.Compose("zhong"); err != nil {
		t.Fatal(err)
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != before {
		t.Fatal("composition cancellation changed original")
	}
}

func TestExperienceProofreadingRejectsStaleSuggestion(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "开头,示例\n", false, 1000)
	clickID(t, d, renderedRows.At(0))
	runWritingProof(state, false)
	if state.writing.proof.id != state.session.Current().ID {
		t.Fatal("missing proof")
	}
	state.session.Current().Replace("改变,示例\r\n")
	runWritingProof(state, true)
	if state.session.Current().Text() != "改变,示例\r\n" {
		t.Fatal("stale edit applied")
	}
}

func TestExperienceProofreadingExistingTypographyEntry(t *testing.T) {
	source := "第一段,示例。\r\n\n[链接,中文](safe.md)\r\n\r\n<span>HTML,中文</span>\n\n`代码,中文` 和 $x,中文$\r\n"
	got := typolint.LintProse(source)
	want := strings.Replace(source, "第一段,示例", "第一段，示例", 1)
	if !got.Changed || got.FixedText != want {
		t.Fatalf("actual %q want %q", got.FixedText, want)
	}
}
