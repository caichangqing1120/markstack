package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/themepack"
	"markstack/internal/workspace"
)

func TestV127GutterReorderPreservesUntouchedBytesBOMCRLFAndFrontmatter(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	// Document on disk with UTF-8 BOM, CRLF, YAML frontmatter, tight list, multi-paragraph quote, and NO trailing newline at EOF.
	body := "---\r\ntitle: Note\r\n---\r\n\r\n- a\r\n- b\r\n- c\r\n\r\n> p1\r\n>\r\n> p2\r\n\r\nFirst tail\r\n\r\nSecond tail"
	diskOrig := "\ufeff" + body
	crlfPath := filepath.Join(t.TempDir(), "crlf-bom.md")
	if err := os.WriteFile(crlfPath, []byte(diskOrig), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(crlfPath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	clickID(t, driver, renderedModeID)
	state.parseEditableMarkdown(state.session.Current().Text())

	count := len(state.parsed.Blocks)
	if count < 6 {
		t.Fatalf("expected >= 6 parsed blocks, got %d", count)
	}

	// 1. Guard YAML frontmatter at block 0 from moving or having another block moved above it.
	if reorderRenderedBlockTo(state, 0, 1) {
		t.Fatal("expected reorderRenderedBlockTo(0, 1) to refuse moving YAML frontmatter")
	}
	if reorderRenderedBlockTo(state, count-1, 0) {
		t.Fatal("expected reorderRenderedBlockTo(last, 0) to refuse moving a block above YAML frontmatter")
	}
	if got := state.session.Current().Text(); got != body {
		t.Fatalf("refused frontmatter reorder mutated document: %q", got)
	}

	// 2. Reordering the last two paragraphs preserves BOM on save, CRLF, frontmatter, tight list (- a\r\n- b\r\n- c),
	// multi-paragraph quote (> p1\r\n>\r\n> p2), and no-newline EOF byte-for-byte.
	if !reorderRenderedBlockTo(state, count-1, count-2) {
		t.Fatalf("reorderRenderedBlockTo(%d, %d) failed: msg=%q", count-1, count-2, state.message)
	}
	wantBody := "---\r\ntitle: Note\r\n---\r\n\r\n- a\r\n- b\r\n- c\r\n\r\n> p1\r\n>\r\n> p2\r\n\r\nSecond tail\r\n\r\nFirst tail"
	if got := state.session.Current().Text(); got != wantBody {
		t.Fatalf("reorder mismatch:\n got: %q\nwant: %q", got, wantBody)
	}

	// 3. Single-step Undo restores exact original bytes; Redo re-applies cleanly and Save preserves UTF-8 BOM + CRLF + no-newline EOF on disk.
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != body {
		t.Fatalf("undo after reorder mismatch:\n got: %q\nwant: %q", got, body)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != wantBody {
		t.Fatalf("redo after reorder mismatch:\n got: %q\nwant: %q", got, wantBody)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	savedBytes, err := os.ReadFile(crlfPath)
	if err != nil || string(savedBytes) != "\ufeff"+wantBody {
		t.Fatalf("saved disk bytes lost UTF-8 BOM, CRLF, or no-newline EOF:\n got: %q\nwant: %q", string(savedBytes), "\ufeff"+wantBody)
	}

	// 4. Reordering across an active code block syncs pending edits and clears stale codeBlock/table editor state.
	codePath := filepath.Join(t.TempDir(), "code.md")
	if err := os.WriteFile(codePath, []byte("Paragraph A\n\n```go\nfmt.Println(1)\n```\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(codePath) {
		t.Fatalf("openFile(code.md) failed: %s", state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if !state.codeBlock.active || state.codeBlock.input == nil {
		t.Fatal("expected active codeBlock editor")
	}
	state.codeBlock.input.MoveTo(0, false)
	state.codeBlock.input.MoveTo(state.codeBlock.input.RuneCount(), true)
	state.codeBlock.input.Insert("fmt.Println(2)")
	if !reorderRenderedBlockTo(state, 1, 0) {
		t.Fatalf("reorder with active codeBlock failed: %q", state.message)
	}
	if state.codeBlock.active || state.table.active {
		t.Fatalf("expected active codeBlock/table cleared after reorder, got code=%v table=%v", state.codeBlock.active, state.table.active)
	}
	wantCodeDoc := "```go\nfmt.Println(2)\n```\n\nParagraph A\n"
	if got := state.session.Current().Text(); got != wantCodeDoc {
		t.Fatalf("codeBlock sync + reorder got %q, want %q", got, wantCodeDoc)
	}
}

func TestV127GutterIMEGuardAndLastBlockDeletion(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	source := "\ufeffFirst paragraph\r\n\r\nSecond paragraph"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))

	// Enter active IME composition in block 0.
	if err := driver.Compose("zhongwen"); err != nil {
		t.Fatal(err)
	}
	if _, composing := state.rich.input.Composition(); !composing {
		t.Fatal("expected active IME composition")
	}

	// Programmatic and UI gutter mutations must refuse while composing without touching committed bytes or dropping preedit.
	if reorderRenderedBlockTo(state, 0, 1) {
		t.Fatal("reorderRenderedBlockTo should refuse during active IME composition")
	}
	convertRenderedBlockKind(state, 0, markdownedit.Heading, 1)
	deleteRenderedBlockAt(state, 1)
	row0 := m12Hit(t, driver, richInputID).Bounds
	if err := driver.Move(row0.X+16, row0.Y+8); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, gutterHandleIDs.At(0))
	if state.gutter.menuOpen {
		t.Fatal("clicking gutter handle during active IME composition must not open gutter menu or steal focus")
	}
	if compRange, composing := state.rich.input.Composition(); !composing || compRange.End <= compRange.Start {
		t.Fatalf("IME composition lost after gutter click: composing=%v range=%+v", composing, compRange)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("committed source changed during IME guard: %q", got)
	}

	// Commit composition, then delete the last block via Gutter Block Menu (canvas.AfterPaint) and verify zero dangling blank lines.
	if err := driver.Type("中文"); err != nil {
		t.Fatal(err)
	}
	state.parseEditableMarkdown(state.session.Current().Text())
	state.gutter.menuOpen = true
	state.gutter.menuBlock = 1
	state.gutter.menuAnchor = ui.Rect{X: 120, Y: 180, Width: 22, Height: 22}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Action index 8 is "Delete Block".
	clickID(t, driver, gutterMenuActionIDs.At(8))
	wantAfterDelete := "\ufeffFirst paragraph中文"
	if got := state.session.Current().Text(); got != wantAfterDelete {
		t.Fatalf("last-block deletion left dangling separator or lost BOM/no-newline:\n got: %q\nwant: %q", got, wantAfterDelete)
	}
}

func TestV127SmartURLPasteParenthesesBracketsAndIdempotentLink(t *testing.T) {
	t.Run("idempotent-same-url-preserves-label", func(t *testing.T) {
		state, driver := testDriver(t)
		orig := "阅读 [官方文档](https://example.com) 说明\n"
		state.session.Current().Replace(orig)
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		vis := state.rich.input.String()
		from := utf8.RuneCountInString(vis[:strings.Index(vis, "官方文档")])
		if err := driver.SelectText(from, from+4); err != nil {
			t.Fatal(err)
		}
		if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "https://example.com"}); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != orig {
			t.Fatalf("idempotent URL paste overwrote link label: got %q, want %q", got, orig)
		}
	})

	t.Run("wikipedia-parentheses-url-and-bracketed-label", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().Replace("参阅 RFC [9110] 与 `arr[0]` [注] 规范\n")
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		vis := state.rich.input.String()
		target := "RFC [9110] 与 arr[0] [注]"
		idx := strings.Index(vis, target)
		if idx < 0 {
			t.Fatalf("target %q not found in visible %q", target, vis)
		}
		from := utf8.RuneCountInString(vis[:idx])
		to := from + utf8.RuneCountInString(target)
		if err := driver.SelectText(from, to); err != nil {
			t.Fatal(err)
		}
		wikiURL := "https://en.wikipedia.org/wiki/Markdown_(markup_language)"
		if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: wikiURL}); err != nil {
			t.Fatal(err)
		}
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		want := "参阅 [RFC \\[9110\\] 与 `arr[0]` \\[注\\]](https://en.wikipedia.org/wiki/Markdown_%28markup_language%29) 规范\n"
		if got := state.session.Current().Text(); got != want {
			t.Fatalf("paren/bracket URL paste mismatch:\n got: %q\nwant: %q", got, want)
		}
	})
}

func TestV127InlineRevealHeadingAndTaskAutoWrapAndURLPaste(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	state.session.Current().Replace("# My Title\n\n# Second Heading\n\n- [ ] Ship Feature\n\n- [ ] Open Docs Now\n")
	clickID(t, driver, renderedModeID)

	// 1. Heading block 0 (# My Title): move caret to 0 and call refreshInlineReveal so prefix inline reveal (# My Title) activates.
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	state.refreshInlineReveal()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.active == nil {
		t.Fatal("expected inline reveal active on heading block at caret 0")
	}
	val := state.rich.input.String()
	titlePos := utf8.RuneCountInString(val[:strings.Index(val, "Title")])
	if err := driver.SelectText(titlePos, titlePos+5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("*"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.HasPrefix(got, "# My *Title*\n") {
		t.Fatalf("auto-wrap * inside heading with inline reveal failed: %q", got)
	}

	// 2. Heading block 1 (# Second Heading): activate inline reveal at caret 0, select "Heading", and auto-wrap '=' highlight.
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(0, false)
	state.refreshInlineReveal()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.active == nil {
		t.Fatal("expected inline reveal active on second heading block")
	}
	val = state.rich.input.String()
	headPos := utf8.RuneCountInString(val[:strings.Index(val, "Heading")])
	if err := driver.SelectText(headPos, headPos+7); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("="); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "# Second ==Heading==\n") {
		t.Fatalf("auto-wrap = inside heading with inline reveal failed: %q", got)
	}

	// 3. Task item 2 (- [ ] Ship Feature): activate inline reveal at caret 0 and auto-wrap ` around "Feature".
	clickID(t, driver, renderedRows.At(2))
	state.rich.input.MoveTo(0, false)
	state.refreshInlineReveal()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.active == nil {
		t.Fatal("expected inline reveal active on task item at caret 0")
	}
	val = state.rich.input.String()
	featPos := utf8.RuneCountInString(val[:strings.Index(val, "Feature")])
	if err := driver.SelectText(featPos, featPos+7); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("`"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "- [ ] Ship `Feature`\n") {
		t.Fatalf("auto-wrap backtick inside task item failed: %q", got)
	}

	// 4. Task item 3 (- [ ] Open Docs Now): activate inline reveal at caret 0, select "Docs", paste URL, and verify selectionHasActiveLink with revealState.active != nil.
	clickID(t, driver, renderedRows.At(3))
	state.rich.input.MoveTo(0, false)
	state.refreshInlineReveal()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.active == nil {
		t.Fatal("expected inline reveal active on second task item at caret 0")
	}
	val = state.rich.input.String()
	docsPos := utf8.RuneCountInString(val[:strings.Index(val, "Docs")])
	if err := driver.SelectText(docsPos, docsPos+4); err != nil {
		t.Fatal(err)
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "https://example.com/task"}); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "- [ ] Open [Docs](https://example.com/task) Now\n") {
		t.Fatalf("URL paste inside task item with inline reveal failed: %q", got)
	}
	state.rich.input.MoveTo(0, false)
	state.refreshInlineReveal()
	val = state.rich.input.String()
	docsPos = utf8.RuneCountInString(val[:strings.Index(val, "Docs")])
	if err := driver.SelectText(docsPos, docsPos+4); err != nil {
		t.Fatal(err)
	}
	if !selectionHasActiveLink(state, richInputID) {
		t.Fatal("expected selectionHasActiveLink == true on linked text inside task item")
	}
}

func TestV127SlashMenuFrontmatterFootnoteWheelScrollAndCompactClamp(t *testing.T) {
	t.Run("frontmatter-inserts-at-top-after-bom-and-refuses-duplicate", func(t *testing.T) {
		state, driver := testDriver(t)
		if err := driver.Resize(1200, 780); err != nil {
			t.Fatal(err)
		}
		orig := "\ufeffFirst paragraph\r\n\r\n"
		fmPath := filepath.Join(t.TempDir(), "fm-crlf.md")
		if err := os.WriteFile(fmPath, []byte(orig), 0o600); err != nil {
			t.Fatal(err)
		}
		if !state.openFile(fmPath) {
			t.Fatalf("openFile(fm-crlf.md) failed: %s", state.message)
		}
		clickID(t, driver, renderedModeID)
		// Activate first paragraph and insert a second paragraph below via Gutter `+` handle.
		clickID(t, driver, renderedRows.At(0))
		row0 := m12Hit(t, driver, richInputID).Bounds
		if err := driver.Move(row0.X+16, row0.Y+8); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, gutterAddHandleIDs.At(0))
		if state.slash.documentID == 0 {
			t.Fatal("expected Slash Menu open after clicking Gutter +")
		}
		if err := driver.Type("frontmatter"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		got := state.session.Current().Text()
		if !strings.HasPrefix(got, "---\r\ntitle: ") || !strings.Contains(got, "\r\n---\r\n\r\nFirst paragraph") {
			t.Fatalf("/frontmatter did not insert at top with CRLF:\n%q", got)
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
			t.Fatal(err)
		}
		savedFM, err := os.ReadFile(fmPath)
		if err != nil || !strings.HasPrefix(string(savedFM), "\ufeff---\r\ntitle: ") {
			t.Fatalf("saved /frontmatter file did not preserve UTF-8 BOM + CRLF:\n%q", string(savedFM))
		}
		// Duplicate /frontmatter must refuse cleanly without corrupting body paragraphs.
		beforeDup := state.session.Current().Text()
		state.parseEditableMarkdown(beforeDup)
		lastIdx := len(state.parsed.Blocks) - 1
		clickID(t, driver, renderedRows.At(lastIdx))
		state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
		if err := driver.Type(" /"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("frontmatter"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.message == "" || strings.Count(state.session.Current().Text(), "title:") != 1 {
			t.Fatalf("expected duplicate /frontmatter refusal, message=%q text=%q", state.message, state.session.Current().Text())
		}
	})

	t.Run("footnote-caret-wheel-scroll-and-740x500-table-stepper-clamp", func(t *testing.T) {
		state, driver := testDriver(t)
		if err := driver.Resize(740, 500); err != nil {
			t.Fatal(err)
		}
		state.session.Current().Replace(strings.Repeat("Paragraph line\n\n", 15))
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
		if err := driver.Type(" /"); err != nil {
			t.Fatal(err)
		}
		if state.slash.documentID == 0 {
			t.Fatal("expected Slash Menu open after typing ' /'")
		}
		// Wheel scroll moves Slash Menu window instead of scrolling the underlying document!
		scrollBefore := state.previewScroll
		if err := driver.Scroll(gfx.ScrollEvent{
			X:       state.slash.rect.X + 20,
			Y:       state.slash.rect.Y + 20,
			DeltaY:  96,
			Precise: true,
		}); err != nil {
			t.Fatal(err)
		}
		if state.slash.scroll <= 0 || state.previewScroll != scrollBefore {
			t.Fatalf("expected Slash Menu wheel scroll > 0 and previewScroll unchanged (%v), got slash.scroll=%d previewScroll=%v", scrollBefore, state.slash.scroll, state.previewScroll)
		}

		// Filter to "table" at 740x500 so the rows x cols stepper footer is visible and check layout bounds.
		if err := driver.Type("table"); err != nil {
			t.Fatal(err)
		}
		if state.slash.rect.Bottom() > 500 || state.slash.rect.Right() > 740 || state.slash.rect.X < 0 || state.slash.rect.Y < 0 {
			t.Fatalf("Slash Menu with table stepper overflowed 740x500 viewport: %+v", state.slash.rect)
		}
		if issues := headless.CheckLayout(driver.Snapshot()); len(issues) > 0 {
			t.Fatalf("Slash Menu at 740x500 reported layout issues: %v", issues)
		}

		// Close Slash Menu, trigger /footnote on a fresh paragraph, and verify caret is placed at end of inserted footnote rather than offset 0.
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		fnPath := filepath.Join(t.TempDir(), "fn.md")
		if err := os.WriteFile(fnPath, []byte("Note\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if !state.openFile(fnPath) {
			t.Fatalf("openFile(fn.md) failed: %s", state.message)
		}
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
		if err := driver.Type(" /"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("footnote"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(state.session.Current().Text(), "[^1]: ") {
			t.Fatalf("/footnote did not insert footnote definition: %q", state.session.Current().Text())
		}
		if !state.rich.active || state.rich.input == nil || state.rich.input.Selection().End == 0 {
			t.Fatalf("expected /footnote caret placed after footnote marker/definition, got active=%v sel=%+v", state.rich.active, state.rich.input.Selection())
		}
	})
}

func TestV127OverlayPrecedenceMutualExclusionAndFocusRestoration(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(900, 700); err != nil {
		t.Fatal(err)
	}
	state.panes.Sidebar = false
	state.panes.Outline = true
	state.session.Current().Replace("# Heading One\n\nParagraph with selectable words.\n\n## Heading Two\n")
	// Refresh the platform-specific titlebar layout after changing the sidebar directly.
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(0, 9); err != nil {
		t.Fatal(err)
	}
	// Selection Bubble is visible when no blocking overlay is open.
	if !m3HasHit(driver, selectionHeadingButtons.At(0)) {
		t.Fatal("expected Selection Bubble visible on non-empty selection without overlays")
	}

	// 1. Open Gutter Block Menu: Selection Bubble must hide, editor typing/scroll must be blocked, and Escape restores richInputID.
	state.gutter.menuOpen = true
	state.gutter.menuBlock = 1
	state.gutter.menuAnchor = ui.Rect{X: 80, Y: 180, Width: 22, Height: 22}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m3HasHit(driver, selectionHeadingButtons.At(0)) {
		t.Fatal("Selection Bubble bled through open Gutter Block Menu")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.gutter.menuOpen || driver.Snapshot().Focused != richInputID {
		t.Fatalf("Escape from Gutter Block Menu did not close/restore focus: open=%v focused=%v", state.gutter.menuOpen, driver.Snapshot().Focused)
	}

	// 2. Mutual exclusion across gutterMenu -> Command Palette -> Appearance -> Stats -> In-Paper TOC -> DocTitleMenu.
	state.gutter.menuOpen = true
	state.gutter.menuBlock = 1
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Opening Command Palette directly dismisses Gutter Menu; Escape closes Command Palette.
	state.cmdReg().execute(cmdIDPaletteCommands)
	if state.gutter.menuOpen || state.palette.query == nil {
		t.Fatalf("opening Command Palette did not dismiss Gutter Menu: gutter=%v palette=%v", state.gutter.menuOpen, state.palette.query != nil)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.palette.query != nil {
		t.Fatal("Escape did not close Command Palette")
	}

	// Open Appearance popover, then trigger Stats card via dismissOtherPopoversForFileContext / Escape focus restoration.
	clickID(t, driver, appearancePopoverID)
	if !state.chrome.appearanceOpen {
		t.Fatal("expected Appearance popover open")
	}
	// Clicking outside on statusStatsID first dismisses Appearance backdrop, then opens Stats card cleanly.
	clickID(t, driver, statusStatsID)
	if state.chrome.appearanceOpen {
		t.Fatal("clicking outside Appearance popover did not dismiss its backdrop")
	}
	if !state.chrome.statsOpen {
		clickID(t, driver, statusStatsID)
	}
	if !state.chrome.statsOpen {
		t.Fatal("expected Stats card open")
	}
	// Escape on DocInfoCard restores focus to statusStatsID.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.statsOpen || driver.Snapshot().Focused != statusStatsID {
		t.Fatalf("Escape on Stats card did not restore statusStatsID focus: stats=%v focused=%v", state.chrome.statsOpen, driver.Snapshot().Focused)
	}

	// Narrow-viewport In-Paper TOC popover Escape focus restoration to statusTOCToggleID, and mutual exclusion when opening Settings.
	clickID(t, driver, statusTOCToggleID)
	if !state.chrome.inPaperTOCPopover {
		t.Fatalf("expected In-Paper TOC popover open at narrow width, toc=%v", state.chrome.inPaperTOCPopover)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.inPaperTOCPopover || driver.Snapshot().Focused != statusTOCToggleID {
		t.Fatalf("Escape on In-Paper TOC popover did not restore statusTOCToggleID focus: toc=%v focused=%v", state.chrome.inPaperTOCPopover, driver.Snapshot().Focused)
	}
	clickID(t, driver, statusTOCToggleID)
	state.cmdReg().execute(cmdIDAppSettings)
	if state.chrome.inPaperTOCPopover || !state.settingsOpen {
		t.Fatalf("opening Settings did not dismiss In-Paper TOC popover: toc=%v settings=%v", state.chrome.inPaperTOCPopover, state.settingsOpen)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Secondary-click single-doc title opens docTitleMenuOpen and Escape closes it cleanly.
	titleRect := state.tree.singleDocTitleRect
	if titleRect.Width <= 0 {
		t.Fatalf("expected non-empty singleDocTitleRect, got %+v", titleRect)
	}
	if err := driver.ClickButton(titleRect.X+8, titleRect.Y+8, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.docTitleMenuOpen {
		t.Fatal("secondary click on singleDocTitleRect did not open docTitleMenuOpen")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.docTitleMenuOpen {
		t.Fatal("Escape did not close docTitleMenuOpen")
	}
}

func TestV127SystemAppearanceCustomThemeSecurityAndPaletteParity(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// 1. Toggle theme from "system" switches cleanly in a single toggle without getting stuck.
	state.preferences.AppearanceMode = "system"
	state.dark = false
	beforeDark := effectiveDarkMode(state)
	state.toggleTheme()
	if state.preferences.AppearanceMode == "system" || state.dark == beforeDark {
		t.Fatalf("toggleTheme from system mode got Stuck: mode=%q dark=%v (was %v)", state.preferences.AppearanceMode, state.dark, beforeDark)
	}

	// 2. Custom themes in .markstack/themes: reject symlinks outside workspace, deduplicate slug collisions, and cache by mtime.
	ws := workspace.CleanResolvedPath(t.TempDir())
	outside := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(outside, []byte(`{"name":"Leaked","light":{"paper":"#ffffff","ink":"#111111","muted":"#666666","accent":"#2563eb"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	themesDir := filepath.Join(ws, ".markstack", "themes")
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	validJSON := `{"name":"Studio Ink","light":{"paper":"#faf9f5","ink":"#1d1c1a","muted":"#6e6a63","accent":"#2563eb"},"dark":{"paper":"#18181b","ink":"#e6e6e8","muted":"#9898a0","accent":"#60a5fa"}}`
	if err := os.WriteFile(filepath.Join(themesDir, "mytheme.json"), []byte(validJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	// Duplicate sanitized slug ("my@theme.json" -> "mytheme" vs "mytheme.json" -> "mytheme")
	if err := os.WriteFile(filepath.Join(themesDir, "my@theme.json"), []byte(`{"name":"Duplicate Slug"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Symlink escape attempt inside .markstack/themes/
	_ = os.Symlink(outside, filepath.Join(themesDir, "leak.json"))

	loaded := loadWorkspaceCustomThemes(ws)
	if len(loaded) != 1 || loaded[0].Key != "custom:mytheme" {
		t.Fatalf("expected exactly 1 safe deduplicated custom theme, got %+v", loaded)
	}
	state.session.Root = ws
	first := state.chrome.workspaceThemes(state.session.Root, state.settingsStore)
	second := state.chrome.workspaceThemes(state.session.Root, state.settingsStore)
	if len(first) != 1 || len(second) != 1 || !state.chrome.customThemes.Loaded() {
		t.Fatalf("expected cached workspaceCustomThemes hit, got first=%d second=%d loaded=%v", len(first), len(second), state.chrome.customThemes.Loaded())
	}

	// 3. Command Palette cross-platform parity & macOS Native Themes menu System Appearance item.
	cmds := state.paletteCtrl().commands()
	present := make(map[string]bool, len(cmds))
	for _, entry := range cmds {
		present[entry.en] = true
	}
	reg := state.cmdReg()
	for _, id := range []commandID{
		cmdIDThemeLight,
		cmdIDThemeDark,
		cmdIDThemeSystem,
		cmdIDViewZen,
		cmdIDViewQuickCapture,
		cmdIDNavBack,
		cmdIDNavForward,
		cmdIDFormatPasteAsMarkdown,
	} {
		spec := reg.mustSpec(id)
		_, pEn := spec.paletteLabels()
		if !present[pEn] {
			t.Fatalf("expected command %v (%q) in Command Palette commands", id, pEn)
		}
	}

	sysSpec := reg.mustSpec(cmdIDThemeSystem)
	menus := state.menuCtrl().buildNativeMenus()
	foundNativeSystemTheme := false
	for _, m := range menus {
		for _, item := range m.Items {
			if item.Title == sysSpec.zh || item.Title == sysSpec.en {
				foundNativeSystemTheme = true
			}
		}
	}
	if !foundNativeSystemTheme {
		t.Fatalf("expected System Appearance (%q / %q) in native Themes menu", sysSpec.zh, sysSpec.en)
	}
}

func TestV127SplitModeToggleAndPersistenceAcrossDocs(t *testing.T) {
	state, driver := testDriver(t)
	dir := t.TempDir()
	mdA := filepath.Join(dir, "a.md")
	mdB := filepath.Join(dir, "b.md")
	txtFile := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(mdA, []byte("# Doc A\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mdB, []byte("# Doc B\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(txtFile, []byte("plain text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(mdA) || !state.openFile(mdB) {
		t.Fatal("failed to open markdown tabs")
	}

	// 1. Entering Split Mode via file menu sets splitMode and shows active split indicator.
	clickID(t, driver, splitModeID)
	if state.mode != splitMode {
		t.Fatalf("expected splitMode after first click, got %v", state.mode)
	}

	// 2. Switching to another .md tab, creating a new .md tab, and visiting a .txt tab and returning all preserve splitMode.
	if !state.openFile(mdA) {
		t.Fatal("failed to switch back to mdA")
	}
	if state.mode != splitMode {
		t.Fatalf("switching to another .md lost splitMode: got %v", state.mode)
	}
	state.newDocument()
	if state.mode != splitMode {
		t.Fatalf("newDocument() lost splitMode: got %v", state.mode)
	}
	if !state.openFile(txtFile) {
		t.Fatal("failed to open plain.txt")
	}
	if state.mode != editMode {
		t.Fatalf("expected plain.txt to force editMode, got %v", state.mode)
	}
	if !state.openFile(mdB) {
		t.Fatal("failed to return to mdB")
	}
	if state.mode != splitMode {
		t.Fatalf("returning from plain.txt to .md lost splitMode: got %v", state.mode)
	}

	// 3. Clicking splitModeID a second time toggles Split Mode OFF back to renderedMode.
	clickID(t, driver, splitModeID)
	if state.mode != renderedMode {
		t.Fatalf("second click on splitModeID did not close splitMode: got %v", state.mode)
	}

	// 4. Topbar Find button, Reference Split pin, and Slide Presentation act as bidirectional toggles.
	clickID(t, driver, findDocumentID)
	if !state.find.open {
		t.Fatal("expected find bar open after first findDocumentID click")
	}
	clickID(t, driver, findDocumentID)
	if state.find.open {
		t.Fatal("expected find bar closed after second findDocumentID click")
	}

	state.pinCurrentToReferencePane()
	if !state.panels.refPane.open {
		t.Fatal("expected reference split open after first pin")
	}
	state.pinCurrentToReferencePane()
	if state.panels.refPane.open {
		t.Fatal("expected reference split closed after second pin on same document")
	}

	reg := state.cmdReg()
	reg.execute(cmdIDViewPresentation)
	if !state.panels.presentation.open {
		t.Fatal("expected presentation open after first execute")
	}
	reg.execute(cmdIDViewPresentation)
	if state.panels.presentation.open {
		t.Fatal("expected presentation closed after second execute")
	}
}

func TestV127LiveTypographyPreviewScalesFontsAndLinksToThemes(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 900); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, settingsWritingID)
	findTextSize := func(prefix string) float32 {
		for _, drawn := range driver.Snapshot().Texts {
			if strings.HasPrefix(drawn.Value, prefix) {
				return drawn.Style.Size
			}
		}
		return 0
	}
	scrollSettings(t, driver, 160)
	bodyPrefix := state.local("纯文本之上见字如面", "Plain text calibrated")
	codePrefix := state.local("# 源码预览", "# Source sample")
	beforeBody := findTextSize(bodyPrefix)
	beforeCode := findTextSize(codePrefix)
	if beforeBody <= 0 || beforeCode <= 0 {
		t.Fatalf("expected specimen body/code text visible, got body=%v code=%v", beforeBody, beforeCode)
	}

	next := state.preferences
	next.ReadingSize = 22
	next.SourceSize = 20
	state.changeSettings(next)
	_ = driver.Move(10, 10)
	afterBody := findTextSize(bodyPrefix)
	afterCode := findTextSize(codePrefix)
	if afterBody <= beforeBody {
		t.Fatalf("expected specimen body font size to grow with ReadingSize: before=%v after=%v", beforeBody, afterBody)
	}
	if afterCode <= beforeCode {
		t.Fatalf("expected specimen code font size to grow with SourceSize: before=%v after=%v", beforeCode, afterCode)
	}

	// Hovering over the pine swatch dot renders an instant floating theme name tooltip.
	pineDotID := settingsPreviewThemeDots.At(3)
	if hit, ok := findHitBounds(driver, pineDotID); !ok {
		t.Fatal("missing pine preview theme dot")
	} else if err := driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	pineName := state.local(builtinThemeFamilies[3].Zh, builtinThemeFamilies[3].En)
	foundTip := false
	for _, drawn := range driver.Snapshot().Texts {
		if drawn.Value == pineName {
			foundTip = true
			break
		}
	}
	if !foundTip {
		t.Fatalf("expected instant hover tooltip %q over theme swatch dot", pineName)
	}

	clickID(t, driver, pineDotID) // pine
	if state.settings.section != settingsWriting {
		t.Fatalf("expected inline theme dot to keep user in settingsWriting, got %v", state.settings.section)
	}
	if themepack.CanonicalKey(state.preferences.ReadingTheme) != "pine" {
		t.Fatalf("expected inline theme dot to switch ReadingTheme to pine, got %q", state.preferences.ReadingTheme)
	}
}
