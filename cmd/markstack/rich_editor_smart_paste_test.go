package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedClickDoesNotSplitEmojiGrapheme(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	state := newModel()
	state.session.Current().Replace("# A👩‍💻B\n")
	canvas := &gfx.Canvas{}
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickID(t, driver, renderedModeID)
	x, _ := state.markdownColumn(state.previewRect)
	value := "A👩‍💻B"
	before := canvas.TextCaret(value, 36, gfx.WeightBold, len("A"))
	after := canvas.TextCaret(value, 36, gfx.WeightBold, len("A👩‍💻"))
	y := state.previewRect.Y + 46 + state.preview.blocks[0].top + 18
	if err := driver.Click(x+(before+after)/2, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	got := state.session.Current().Text()
	if got != "# AX👩‍💻B\n" && got != "# A👩‍💻XB\n" {
		t.Fatalf("click split a grapheme cluster: %q", got)
	}
}

func TestRenderedEditableHeadingAfterSetextFallback(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Setext\n======\n\n# Later\n")
	clickID(t, driver, renderedModeID)
	index := len(state.parsed.Blocks) - 1
	clickID(t, driver, renderedRows.At(index))
	if driver.Snapshot().Focused != richInputID {
		t.Fatalf("later heading could not be edited: %s", state.message)
	}
	if err := driver.Type("续"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Setext\n======\n\n# Later续\n" {
		t.Fatalf("source after later heading edit = %q", got)
	}
}

func TestRenderedEditableHeadingAfterNestedList(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- parent\n  - nested\n\n# Later\n")
	clickID(t, driver, renderedModeID)
	index := len(state.parsed.Blocks) - 1
	clickID(t, driver, renderedRows.At(index))
	if driver.Snapshot().Focused != richInputID {
		t.Fatalf("later heading could not be edited: %s", state.message)
	}
	if err := driver.Type("续"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- parent\n  - nested\n\n# Later续\n" {
		t.Fatalf("source after nested list = %q", got)
	}
}

func TestRenderedEditUpdatesDirtyTabInSameFrame(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("续"); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "未保存") {
		t.Fatal("current rendered edit did not update the dirty indicator")
	}
}

func TestRenderedUndoClearsDirtyTabInSameFrame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.md")
	if err := os.WriteFile(path, []byte("# Heading\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("续"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Dirty() || hasText(driver, "• undo.md") {
		t.Fatalf("undo left a dirty tab: text=%q dirty=%v", state.session.Current().Text(), state.session.Current().Dirty())
	}
}

func TestRenderedCompositionCommitsOnlyAfterIMEFinishes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ime.md")
	if err := os.WriteFile(path, []byte("# 原文\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "# 原文\n" || state.session.Current().Dirty() {
		t.Fatalf("composition changed document: %q", state.session.Current().Text())
	}
	if err := driver.Compose("pinyin"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "# 原文\n" || state.session.Current().Dirty() {
		t.Fatalf("updated composition changed document: %q", state.session.Current().Text())
	}
	if err := driver.Type("拼音"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# 原文拼音\n" {
		t.Fatalf("IME commit = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# 原文\n" || state.session.Current().Dirty() {
		t.Fatalf("IME undo = %q dirty=%v", got, state.session.Current().Dirty())
	}
}

func TestRenderedSaveConflictRetainsEditedBuffer(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "conflict.md")
	if err := os.WriteFile(path, []byte("# Original\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type(" local"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# External\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state.saveActive(false)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "# External\n" || state.session.Current().Text() != "# Original local\n" || !state.session.Current().Dirty() {
		t.Fatalf("conflict file=%q buffer=%q dirty=%v err=%v", data, state.session.Current().Text(), state.session.Current().Dirty(), err)
	}
}

func TestRenderedCloseSaveConflictKeepsPendingDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "close-conflict.md")
	if err := os.WriteFile(path, []byte("# Original\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type(" local"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# External\n"), 0644); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tabClose.At(state.session.Active))
	if state.session.Pending() == nil {
		t.Fatal("rendered dirty tab closed without confirmation")
	}
	clickID(t, driver, saveConfirmID)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "# External\n" || state.session.Pending() == nil || state.session.Current().Text() != "# Original local\n" {
		t.Fatalf("failed close save file=%q pending=%v draft=%q err=%v", data, state.session.Pending(), state.session.Current().Text(), err)
	}
	clickID(t, driver, cancelConfirmID)
	if state.session.Pending() != nil || !state.session.Current().Dirty() {
		t.Fatal("cancel after conflict lost rendered draft")
	}
}

func TestRichEditorSmartSelectionAutoWrapAndUndoBOMCRLF(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		expect string
	}{
		{name: "italic-asterisk", key: "*", expect: "*中文word*"},
		{name: "inline-code-backtick", key: "`", expect: "`中文word`"},
		{name: "strike-tilde", key: "~", expect: "~~中文word~~"},
		{name: "highlight-equals", key: "=", expect: "==中文word=="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "autowrap.md")
			body := "前导 中文word 尾部"
			raw := "\xef\xbb\xbf<!-- keep -->\r\n\r\n" + body + "\r\n\r\nTail **untouched**\r\n"
			if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			state.openFile(path)
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(1))
			// Select "中文word" (runes 3..9 in "前导 中文word 尾部")
			if err := driver.SelectText(3, 9); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type(tc.key); err != nil {
				t.Fatal(err)
			}
			wantWrapped := "<!-- keep -->\r\n\r\n前导 " + tc.expect + " 尾部\r\n\r\nTail **untouched**\r\n"
			if got := state.session.Current().Text(); got != wantWrapped {
				t.Fatalf("auto-wrap %q got %q, want %q", tc.key, got, wantWrapped)
			}
			if !state.rich.active || state.rich.input.Selection() != (text.Range{Start: 3, End: 9}) {
				t.Fatalf("wrapped inner text selection lost: active=%v sel=%+v", state.rich.active, state.rich.input.Selection())
			}
			// Single undo step reverts the wrap cleanly
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			wantPlain := "<!-- keep -->\r\n\r\n" + body + "\r\n\r\nTail **untouched**\r\n"
			if got := state.session.Current().Text(); got != wantPlain || state.session.Current().Dirty() {
				t.Fatalf("single undo got %q dirty=%v, want %q", got, state.session.Current().Dirty(), wantPlain)
			}
			// Redo reapplies and save preserves UTF-8 BOM + CRLF
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != wantWrapped {
				t.Fatalf("redo got %q, want %q", got, wantWrapped)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(saved, []byte("\xef\xbb\xbf"+wantWrapped)) {
				t.Fatalf("saved bytes altered BOM/CRLF: %q (err=%v)", saved, err)
			}
		})
	}
}

func TestRichEditorPasteURLToLinkAndNormalTextPasteBOMCRLF(t *testing.T) {
	t.Run("paste-http-and-https-wraps-link-in-one-undo", func(t *testing.T) {
		for _, rawClip := range []string{"https://example.com/docs?q=1#top", "  http://localhost:8080/api  "} {
			trimmed := strings.TrimSpace(rawClip)
			path := filepath.Join(t.TempDir(), "paste-url.md")
			raw := "\xef\xbb\xbf# 标题\r\n\r\n阅读 官方文档 说明\r\n"
			if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			state.openFile(path)
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(1))
			// Select "官方文档" (runes 3..7 in "阅读 官方文档 说明")
			if err := driver.SelectText(3, 7); err != nil {
				t.Fatal(err)
			}
			if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: rawClip}); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			wantLinked := "# 标题\r\n\r\n阅读 [官方文档](" + trimmed + ") 说明\r\n"
			if got := state.session.Current().Text(); got != wantLinked {
				t.Fatalf("paste URL %q got %q, want %q", rawClip, got, wantLinked)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			wantPlain := "# 标题\r\n\r\n阅读 官方文档 说明\r\n"
			if got := state.session.Current().Text(); got != wantPlain || state.session.Current().Dirty() {
				t.Fatalf("single undo after URL paste got %q dirty=%v", got, state.session.Current().Dirty())
			}
			if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
				t.Fatal(err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(saved, []byte("\xef\xbb\xbf"+wantLinked)) {
				t.Fatalf("saved URL-paste file altered BOM/CRLF: %q (err=%v)", saved, err)
			}
		}
	})

	t.Run("normal-text-or-unsafe-paste-replaces-selection", func(t *testing.T) {
		for _, sample := range []struct {
			clip string
			want string
		}{
			{"普通替换文本", "阅读 普通替换文本 说明\n"},
			{"https://a.example.com https://b.example.com", "阅读 https://a.example.com https://b.example.com 说明\n"},
			{"javascript:alert(1)", "阅读 javascript:alert(1) 说明\n"},
		} {
			state, driver := testDriver(t)
			state.session.Current().Replace("阅读 官方文档 说明\n")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(3, 7); err != nil {
				t.Fatal(err)
			}
			if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: sample.clip}); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != sample.want {
				t.Fatalf("paste %q over selection got %q, want %q", sample.clip, got, sample.want)
			}
		}
	})

	t.Run("cross-link-boundary-fallthrough-clears-no-bogus-message", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("前缀 [已有链接](https://a.example.com) 尾部\n")
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		// Select across the link boundary ("链接 尾部") so smart-wrap / SetLink declines and falls through
		if err := driver.SelectText(5, 10); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("*"); err != nil {
			t.Fatal(err)
		}
		if state.message != "" {
			t.Fatalf("smart-wrap fallthrough leaked bogus error message: %q", state.message)
		}

		state2, driver2 := testDriver(t)
		state2.session.Current().Replace("前缀 [已有链接](https://a.example.com) 尾部\n")
		clickID(t, driver2, renderedModeID)
		clickID(t, driver2, renderedRows.At(0))
		if err := driver2.SelectText(5, 10); err != nil {
			t.Fatal(err)
		}
		if _, err := state2.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "https://b.example.com"}); err != nil {
			t.Fatal(err)
		}
		if state2.message != "" {
			t.Fatalf("URL-paste fallthrough leaked bogus error message: %q", state2.message)
		}
	})
}

func TestRichEditorSmartWrapAndPasteURLRespectIMEComposition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ime-guard.md")
	original := []byte("\xef\xbb\xbf# 标题\r\n\r\n前导 选区文字 尾部\r\n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(3, 7); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	// Highlight a sub-clause inside active IME preedit (keeps composing == true with non-empty selection)
	if _, err := state.onRenderedTextEvent(app.TextEvent{
		Kind:            app.TextSetMarked,
		Text:            "nihao",
		MarkedSelection: app.TextRange{Start: 0, End: 2},
	}); err != nil {
		t.Fatal(err)
	}
	if _, composing := state.rich.input.Composition(); !composing || state.rich.input.Selection().Start == state.rich.input.Selection().End {
		t.Fatalf("expected active IME composition with non-empty preedit clause selection, got sel=%+v", state.rich.input.Selection())
	}
	committedBefore := state.session.Current().Text()
	// Verify preedit updates with wrap chars & URL paste during active composition never auto-wrap or touch committed source
	for _, preedit := range []string{"*nihao", "`nihao", "~nihao", "=nihao"} {
		if _, err := state.onRenderedTextEvent(app.TextEvent{
			Kind:            app.TextSetMarked,
			Text:            preedit,
			MarkedSelection: app.TextRange{Start: 0, End: 2},
		}); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != committedBefore || state.session.Current().Dirty() {
			t.Fatalf("preedit %q during IME composition mutated committed source: %q", preedit, state.session.Current().Text())
		}
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(state.session.Current().Text(), "](") {
		t.Fatalf("URL paste during IME composition unexpectedly created Markdown link: %q", state.session.Current().Text())
	}
	// Re-enter active preedit and verify Cmd+S never writes uncommitted IME text to disk
	if err := driver.Compose("zhongwen"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("uncommitted IME preedit leaked to disk: %q (err=%v)", saved, err)
	}
}

func TestRichEditorBubbleHeadingPillsSlashSectionsAndGutterPlus(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("First paragraph\n\n- [x] Completed task\n\n```go\nfmt.Println(1)\n```\n")
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	// Leading H1/H2/H3 pills are visible in Selection Bubble Capsule and toggle heading level
	clickID(t, driver, selectionHeadingButtons.At(1)) // H2
	if !strings.HasPrefix(state.session.Current().Text(), "## First paragraph\n") {
		t.Fatalf("bubble H2 pill did not convert paragraph to H2: %q", state.session.Current().Text())
	}
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	if !m12Hit(t, driver, selectionHeadingButtons.At(1)).Selected {
		t.Fatal("expected active H2 pill marked Selected in bubble")
	}
	clickID(t, driver, selectionHeadingButtons.At(1)) // toggle H2 off -> Paragraph
	if !strings.HasPrefix(state.session.Current().Text(), "First paragraph\n") {
		t.Fatalf("bubble H2 pill did not toggle back to paragraph: %q", state.session.Current().Text())
	}

	// Hover active first block (richInputID) and verify side-by-side 22x22 `+` and `⋮⋮` handles appear
	row0 := m12Hit(t, driver, richInputID).Bounds
	if err := driver.Move(row0.X+16, row0.Y+8); err != nil {
		t.Fatal(err)
	}
	plusHit := m12Hit(t, driver, gutterAddHandleIDs.At(0))
	gripHit := m12Hit(t, driver, gutterHandleIDs.At(0))
	if plusHit.Bounds.Width != 22 || plusHit.Bounds.Height != 22 || gripHit.Bounds.Width != 22 || gripHit.Bounds.Height != 22 || plusHit.Bounds.Right() > gripHit.Bounds.X {
		t.Fatalf("expected 22x22 side-by-side + and grip handles, got plus=%+v grip=%+v", plusHit.Bounds, gripHit.Bounds)
	}
	// Clicking `+` inserts a new paragraph below and opens the grouped `/` Slash Menu
	clickID(t, driver, gutterAddHandleIDs.At(0))
	if state.slash.documentID == 0 || !hasText(driver, "基础排版") {
		t.Fatalf("gutter + handle did not open grouped slash menu: slash=%+v", state.slash)
	}
}
