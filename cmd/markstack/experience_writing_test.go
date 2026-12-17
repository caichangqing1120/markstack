package main

import (
	"github.com/vivaui/viva/app"
	"path/filepath"
	"strings"
	"testing"
)

func TestExperienceSentence(t *testing.T) {
	s := "首句。“Go 1.26 works!”下一句。"
	a, b := sentenceRange(s, strings.Index(s, "works"))
	if s[a:b] != "“Go 1.26 works!”" {
		t.Fatalf("focused %q", s[a:b])
	}
}

func TestExperienceProofreading(t *testing.T) {
	s := "错词,示例。\r\n\r\n`错词` $错词$ [错词](x) <span>错词</span>\r\n\r\n~~~\r\n错词\r\n~~~"
	findings := writingFindings(s, []writingTerm{{"错词", "正词"}})
	if len(findings) != 2 || findings[0].replacement != "正词" || findings[1].replacement != "，" {
		t.Fatalf("findings=%+v", findings)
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
	got := lintWritingProse(source)
	want := strings.Replace(source, "第一段,示例", "第一段，示例", 1)
	if !got.Changed || got.FixedText != want {
		t.Fatalf("actual %q want %q", got.FixedText, want)
	}
}
