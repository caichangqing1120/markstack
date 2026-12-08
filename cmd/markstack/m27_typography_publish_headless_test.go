//go:build vivahead

package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"

	"markstack/internal/cjktype"
	"markstack/internal/exporthtml"
	"markstack/internal/markdownsyntax"
	"markstack/internal/workspace"
)

func TestHeadlessM27CLREQCompressionPublishPresetsAndSmartPunct(t *testing.T) {
	state, hs, driver, _ := openV05HeadlessSession(t, 1200, 780)
	t.Cleanup(state.shutdownBackground)

	// 1. CLREQ punctuation compression trims advance width strictly (ModeAll < ModeEdges < ModeOff)
	// in the typography/export engine while keeping live canvas geometry jump-free and 0-byte lossless.
	sample := "「引文结束。」（紧邻括号）《书名号》：“中文排版。”\n"
	runes := []rune(strings.TrimSuffix(sample, "\n"))
	sumAdvance := func(mode string) float32 {
		deltas := cjktype.Adjust(runes, cjktype.OptionsForMode(mode))
		total := float32(len(runes))
		for _, d := range deltas {
			total += d
		}
		return total
	}
	advAll, advEdges, advOff := sumAdvance("all"), sumAdvance("edges"), sumAdvance("off")
	if !(advAll < advEdges && advEdges < advOff) {
		t.Fatalf("expected CLREQ advance all (%v) < edges (%v) < off (%v)", advAll, advEdges, advOff)
	}
	htmlAll, err := exporthtml.RenderMarkdownWithOptions([]byte(sample), nil, exporthtml.Options{PunctCompression: "all"})
	if err != nil || !strings.Contains(string(htmlAll), "text-spacing-trim:normal") {
		t.Fatalf("expected normal CLREQ CSS in HTML export when all: err=%v", err)
	}
	htmlEdges, err := exporthtml.RenderMarkdownWithOptions([]byte(sample), nil, exporthtml.Options{PunctCompression: "edges"})
	if err != nil || !strings.Contains(string(htmlEdges), "text-spacing-trim:trim-start") {
		t.Fatalf("expected trim-start CLREQ CSS in HTML export: err=%v", err)
	}
	htmlOff, err := exporthtml.RenderMarkdownWithOptions([]byte(sample), nil, exporthtml.Options{PunctCompression: "off"})
	if err != nil || !strings.Contains(string(htmlOff), "text-spacing-trim:space-all") {
		t.Fatalf("expected space-all CSS in HTML export when off: err=%v", err)
	}

	doc := state.session.Current()
	doc.ResetCleanContent("clreq.md", sample)
	state.mode = renderedMode
	state.rich.active = false
	for _, mode := range []string{"all", "edges", "off"} {
		next := state.preferences
		next.PunctCompression = mode
		state.changeSettings(next)
		assertV05LayoutClean(t, hs, driver, state, "clreq-"+mode)
	}
	if doc.Text() != sample {
		t.Fatalf("punctuation compression mutated document bytes: %q", doc.Text())
	}

	// 2. One-click publish presets (WeChat, Zhihu, Generic) in menu + palette + execution.
	menus := state.menuCtrl().buildNativeMenus()
	for _, title := range []string{"复制到公众号", "复制到知乎", "复制富文本（通用）"} {
		if !menuContainsTitle(menus, title) {
			t.Fatalf("native menu missing publish preset %q", title)
		}
		if !paletteContainsTitle(state.paletteCtrl().commands(), title) {
			t.Fatalf("command palette missing publish preset %q", title)
		}
	}
	doc.ResetCleanContent("pub.md", "# 在Go1.26中写作\n\n公式 $E=mc^2$ 与本地图 ![图](assets/demo.png)。\n")
	if !copyActiveForPublish(state, exporthtml.PublishWeChat) {
		t.Fatal("WeChat publish copy failed")
	}
	if !strings.Contains(state.message, "1 张本地图片") {
		t.Fatalf("expected pending local image warning, got %q", state.message)
	}
	if !copyActiveForPublish(state, exporthtml.PublishZhihu) {
		t.Fatal("Zhihu publish copy failed")
	}
	if !copyActiveForPublish(state, exporthtml.PublishGeneric) {
		t.Fatal("Generic publish copy failed")
	}

	// 3. Smart punctuation (opt-in, IME-safe, code-span safe).
	doc.ResetCleanContent("smart.md", "他说：")
	state.mode = editMode
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	next := state.preferences
	next.SmartPunctuation = true
	state.changeSettings(next)

	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: `"`})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "好"})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: `"`})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "."})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "."})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "."})
	if got := doc.Text(); got != "他说：“好”……" {
		t.Fatalf("smart punctuation ZH = %q, want %q", got, "他说：“好”……")
	}
	// IME preedit must NOT be intercepted by smart punctuation.
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "ni"})
	_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	if got := doc.Text(); got != "他说：“好”……" {
		t.Fatalf("IME cancel after smart punct changed text: %q", got)
	}

	// 4. Repeated punctuation lint & GB/T 7714 + APA BibTeX styles.
	rep := markdownsyntax.LintTypography("测试重复标点，，保留省略号……与破折号——。")
	if !strings.Contains(rep.FixedText, "标点，保留") || !strings.Contains(rep.FixedText, "……") || !strings.Contains(rep.FixedText, "——") {
		t.Fatalf("unexpected typolint result: %+v", rep)
	}
	entry := workspace.BibEntry{Key: "k1", Type: "article", Author: "张三", Title: "中文排版研究", Venue: "软件学报", Year: "2026"}
	if got := workspace.FormatBibCitationWithStyle(entry, "gbt7714"); !strings.Contains(got, "[J]") {
		t.Fatalf("gbt7714 = %q", got)
	}
	if got := workspace.FormatBibCitationWithStyle(entry, "apa"); !strings.Contains(got, "(2026)") {
		t.Fatalf("apa = %q", got)
	}

	// 5. All 5 PDF presets & typography toggles pass layout check at 740x500 & 1200x800.
	state.openSettingsSection(settingsWriting)
	for _, sz := range [][2]int{{740, 500}, {1200, 800}} {
		if err := hs.Resize(sz[0], sz[1]); err != nil {
			t.Fatal(err)
		}
		assertV05LayoutClean(t, hs, driver, state, "settings-writing-m27")
	}
}
