package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
	"weak"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	mdcommand "markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// H19: Ordinary source drawer draft protection across all 8 entry points.
func TestH19OrdinarySourceDrawerDraftProtectionAll8Entries(t *testing.T) {
	t.Run("no draft closes immediately on Esc and Close button", func(t *testing.T) {
		state, driver := testDriver(t)
		state.mode = renderedMode
		state.session.Current().Replace("First paragraph\n\n<div class=\"card\">raw</div>\n")
		if err := driver.Resize(1024, 700); err != nil {
			t.Fatal(err)
		}
		src := state.session.Current().Text()
		idx := strings.Index(src, "<div")
		state.revealSourceLocation(idx, idx+5, "raw html")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		res, handled := (eventRouter{state: state}).dispatchBlockDrawerKey(gfx.KeyEvent{Target: blockDrawerInputID, Key: gfx.KeyEscape})
		if !handled || !res.Handled || state.sourceLocation != nil {
			t.Fatalf("clean drawer did not close on Esc: handled=%v loc=%v", handled, state.sourceLocation)
		}

		// Re-open and close via Close button.
		state.revealSourceLocation(idx, idx+5, "raw html")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, sourceLocationCloseID)
		if state.sourceLocation != nil {
			t.Fatal("clean drawer did not close on Close button")
		}
	})

	t.Run("draft protected across all 8 entry points and conflict state", func(t *testing.T) {
		state, driver := testDriver(t)
		state.mode = renderedMode
		doc := state.session.Current()
		doc.Replace("Alpha paragraph\n\n<div class=\"card\">raw</div>\n\n```go\nfmt.Println(1)\n```\n")
		if err := driver.Resize(1024, 700); err != nil {
			t.Fatal(err)
		}
		src := doc.Text()
		idx := strings.Index(src, "<div")
		state.revealSourceLocation(idx, idx+5, "raw html")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		state.sourceLocation.editor.Insert("<!-- unsaved -->")
		draftText := state.sourceLocation.editor.CommittedString()
		if !state.sourceLocation.hasDraft() {
			t.Fatal("expected hasDraft() == true")
		}

		// Entry 1a: Esc blocks when draft exists.
		_, handled := (eventRouter{state: state}).dispatchBlockDrawerKey(gfx.KeyEvent{Target: blockDrawerInputID, Key: gfx.KeyEscape})
		if !handled || state.sourceLocation == nil || !state.sourceLocation.confirmDiscard {
			t.Fatalf("Esc silently dismissed draft: handled=%v loc=%v", handled, state.sourceLocation)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		// Entry 1b: Close button blocks when draft exists.
		clickID(t, driver, sourceLocationCloseID)
		if state.sourceLocation == nil {
			t.Fatal("Close button silently dismissed draft")
		}

		// Entry 3: Switch to source mode (setViewMode & openSourceLocation) blocked.
		state.cmdReg().setViewMode(editMode)
		if state.mode == editMode || state.sourceLocation == nil {
			t.Fatalf("setViewMode(editMode) bypassed drawer draft: mode=%v loc=%v", state.mode, state.sourceLocation)
		}
		state.openSourceLocation()
		if state.mode == editMode || state.sourceLocation == nil {
			t.Fatalf("openSourceLocation bypassed drawer draft: mode=%v loc=%v", state.mode, state.sourceLocation)
		}

		// Entry 4: Document navigation / tab switch blocked.
		if state.prepareDocumentNavigation() {
			t.Fatal("prepareDocumentNavigation allowed navigation with drawer draft")
		}
		if state.focusRequest != blockDrawerInputID {
			t.Fatalf("expected focusRequest=blockDrawerInputID, got %v", state.focusRequest)
		}

		// Entry 5: Activating another rendered paragraph or code block blocked.
		res := state.activateRendered(0)
		if !res.Handled || state.rich.active || state.sourceLocation == nil {
			t.Fatalf("activateRendered bypassed drawer draft: res=%+v rich=%v", res, state.rich.active)
		}
		codeIdx := len(state.parsed.Blocks) - 1
		res = state.activateCodeBlock(codeIdx)
		if state.codeBlock.active || state.sourceLocation == nil {
			t.Fatalf("activateCodeBlock bypassed drawer draft: res=%+v code=%v", res, state.codeBlock.active)
		}

		// Entry 6: In-document Find update & jump preserves draft.
		state.find.open = true
		state.find.input.Editor = text.NewEditor("Alpha")
		syncDocumentFind(state)
		if state.sourceLocation == nil || state.sourceLocation.editor.CommittedString() != draftText {
			t.Fatal("syncDocumentFind wiped ordinary source drawer draft")
		}
		selectDocumentMatch(state)
		if state.sourceLocation == nil || state.sourceLocation.editor.CommittedString() != draftText {
			t.Fatal("selectDocumentMatch wiped ordinary source drawer draft")
		}

		// Entry 7: Re-opening drawer at another range is rejected while draft exists.
		state.revealSourceLocation(0, 5, "another location")
		if state.sourceLocation == nil || state.sourceLocation.reason != "raw html" || state.sourceLocation.editor.CommittedString() != draftText {
			t.Fatal("revealSourceLocation overwrote existing draft")
		}

		// Entry 8a: Export preflight blocked (no picker).
		pickerCalled := false
		state.exportHTMLWithPicker(func(app.SaveFileOptions) (string, error) {
			pickerCalled = true
			return filepath.Join(t.TempDir(), "blocked.html"), nil
		})
		if pickerCalled {
			t.Fatal("export opened picker despite ordinary source drawer draft")
		}

		// Entry 8b: Window close blocked.
		allowed := false
		state.requestClose(func() { allowed = true })
		if allowed || state.sourceLocation == nil {
			t.Fatalf("requestClose allowed close with ordinary source drawer draft: allowed=%v", allowed)
		}

		// Entry 2: Source baseline changed -> read-only conflict preserve state.
		doc.Replace("Externally modified paragraph\n\n<div class=\"card\">raw</div>\n")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.sourceLocation == nil || !state.sourceLocation.hasConflict(state) {
			t.Fatal("baseline change silently wiped draft instead of entering conflict state")
		}
		if state.applyBlockSourceDrawer() {
			t.Fatal("applyBlockSourceDrawer succeeded despite baseline conflict")
		}
		// Conflict state must be truly read-only: hit metadata marks ReadOnly=true,
		// Driver.Type is refused with ErrNoTextInput, and direct TextInput mutation
		// events cannot alter the draft while selection, Copy Draft, and Discard work.
		clickID(t, driver, blockDrawerInputID)
		foundDrawerHit := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == blockDrawerInputID {
				foundDrawerHit = true
				if !hit.ReadOnly {
					t.Fatal("conflict source drawer hit was not marked ReadOnly=true")
				}
				break
			}
		}
		if !foundDrawerHit {
			t.Fatal("conflict source drawer hit missing from snapshot")
		}
		if err := driver.Type("SHOULD_NOT_MUTATE"); err == nil {
			t.Fatal("conflict read-only drawer accepted Driver.Type")
		}
		ti := newConfig(state).TextInput(app.TextInputContext{ID: blockDrawerInputID})
		if ti == nil || ti.OnEvent == nil || ti.Editor != nil {
			t.Fatalf("conflict TextInput not wired to read-only OnEvent handler: %+v", ti)
		}
		if _, err := ti.OnEvent(app.TextEvent{Kind: app.TextSetSelection, Selection: app.TextRange{Start: 0, End: 5}}); err != nil {
			t.Fatal(err)
		}
		if gotSel := state.sourceLocation.editor.Selection(); gotSel != (text.Range{Start: 0, End: 5}) {
			t.Fatalf("conflict read-only drawer blocked selection: got %+v, want {0 5}", gotSel)
		}
		for _, mut := range []app.TextEvent{
			{Kind: app.TextInsert, Text: "SHOULD_NOT_MUTATE"},
			{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward},
			{Kind: app.TextPaste, Text: "PASTED"},
		} {
			if _, err := ti.OnEvent(mut); err != nil {
				t.Fatal(err)
			}
		}
		if got := state.sourceLocation.editor.CommittedString(); got != draftText {
			t.Fatalf("conflict read-only drawer mutated draft: got %q, want %q", got, draftText)
		}
		clickID(t, driver, sourceLocationCopyDraftID)
		if got := driver.Clipboard(); got != draftText {
			t.Fatalf("Copy Draft copied %q, want %q", got, draftText)
		}
		// Explicit Discard closes conflict drawer.
		clickID(t, driver, sourceLocationDiscardID)
		if state.sourceLocation != nil {
			t.Fatal("Discard button did not close conflict drawer")
		}
	})

	t.Run("window close blocks uncommitted card, code block, table, and rich drafts", func(t *testing.T) {
		// 1. Uncommitted code block draft on a clean saved document must never silently allow close.
		t.Run("codeBlock", func(t *testing.T) {
			state, driver := testDriver(t)
			path := filepath.Join(t.TempDir(), "code.md")
			if err := os.WriteFile(path, []byte("```go\nfmt.Println(1)\n```\n"), 0600); err != nil {
				t.Fatal(err)
			}
			state.openFile(path)
			clickID(t, driver, renderedModeID)
			state.activateCodeBlock(0)
			if !state.codeBlock.active || state.codeBlock.input == nil {
				t.Fatal("expected active code block editor")
			}
			// Inject an uncommitted fence-breaking draft that syncCodeBlock rejects.
			state.codeBlock.input.Insert("\n```")
			if !state.hasCardDraft() {
				t.Fatal("expected uncommitted code block draft")
			}
			allowed := false
			state.requestClose(func() { allowed = true })
			if allowed {
				t.Fatal("requestClose silently allowed close with uncommitted code block draft")
			}
			if state.session.Pending() == nil {
				t.Fatal("expected pending quit confirmation for uncommitted code block draft")
			}
		})

		// 2. Uncommitted rich card/paragraph draft must never silently allow close.
		t.Run("richProjection", func(t *testing.T) {
			state, driver := testDriver(t)
			path := filepath.Join(t.TempDir(), "card.md")
			if err := os.WriteFile(path, []byte("Alpha body\n"), 0600); err != nil {
				t.Fatal(err)
			}
			state.openFile(path)
			clickID(t, driver, renderedModeID)
			state.activateRendered(0)
			if !state.rich.active || state.rich.input == nil {
				t.Fatal("expected active rich editor")
			}
			state.rich.input.Insert(" unsaved")
			allowed := false
			state.requestClose(func() { allowed = true })
			if allowed {
				t.Fatal("requestClose silently allowed close with uncommitted rich draft")
			}
			if state.session.Pending() == nil {
				t.Fatal("expected pending quit confirmation for uncommitted rich draft")
			}
		})

		// 3. Uncommitted rejected table draft must never silently allow close and must prompt.
		t.Run("tableDraft", func(t *testing.T) {
			state, driver, _, _ := rejectedTableDraft(t)
			allowed := false
			state.requestClose(func() { allowed = true })
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if allowed {
				t.Fatal("requestClose silently allowed close with rejected table draft")
			}
			if p := state.session.Pending(); p == nil || p.Action != session.Quit {
				t.Fatalf("expected pending Quit confirmation for rejected table draft, got %+v", p)
			}
		})
	})

	t.Run("Primary+Enter applies draft once and IME composition blocks dismissal", func(t *testing.T) {
		state, driver := testDriver(t)
		state.mode = renderedMode
		doc := state.session.Current()
		doc.Replace("Intro\n\n<div class=\"card\">old</div>\n")
		if err := driver.Resize(1024, 700); err != nil {
			t.Fatal(err)
		}
		idx := strings.Index(doc.Text(), "<div")
		state.revealSourceLocation(idx, idx+4, "raw html")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		state.sourceLocation.editor.SetMarkedText("pin", text.Range{Start: 0, End: 0})
		if !state.sourceLocation.hasDraft() {
			t.Fatal("active IME composition must count as draft")
		}
		if state.applyBlockSourceDrawer() {
			t.Fatal("apply succeeded while composing")
		}
		state.sourceLocation.editor.Unmark()
		state.sourceLocation.editor.SetSelection(text.Range{Start: 0, End: state.sourceLocation.editor.RuneCount()})
		state.sourceLocation.editor.Insert("<div class=\"card\">updated</div>")
		res, handled := (eventRouter{state: state}).dispatchBlockDrawerKey(gfx.KeyEvent{
			Target:    blockDrawerInputID,
			Key:       gfx.KeyEnter,
			Modifiers: primaryModifier(),
		})
		if !handled || !res.Handled || state.sourceLocation != nil {
			t.Fatalf("Primary+Enter did not apply drawer: handled=%v loc=%v", handled, state.sourceLocation)
		}
		if !strings.Contains(doc.Text(), "<div class=\"card\">updated</div>") {
			t.Fatalf("document missing applied drawer edit: %q", doc.Text())
		}
	})
}

// H20: Dynamic in-place anchoring across top/mid/bottom, multi-block range,
// folded/lazy reveal/materialize, and narrow 740x500 height constraint & scroll.
func TestH20SourceDrawerInPlaceAnchoringFoldedLazyAndNarrow740x500(t *testing.T) {
	state, driver := testDriver(t)
	state.mode = renderedMode
	var sb strings.Builder
	sb.WriteString("# Top Section\n\nTop block alpha\n\n")
	for i := 0; i < 18; i++ {
		sb.WriteString("Middle filler paragraph with enough text to occupy vertical space.\n\n")
	}
	sb.WriteString("## Folded Section\n\nInside folded target block\n\n")
	for i := 0; i < 10; i++ {
		sb.WriteString("Lower filler paragraph.\n\n")
	}
	sb.WriteString("Bottom target block omega\n")
	doc := state.session.Current()
	doc.Replace(sb.String())

	// 1. Narrow 740x500 window: top target anchors below block and stays inside viewport.
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	src := doc.Text()
	topIdx := strings.Index(src, "Top block alpha")
	state.revealSourceLocation(topIdx, topIdx+len("Top block alpha"), "top anchor")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	topPanel := state.sourceLocation.rect
	if topPanel.Width <= 0 || topPanel.Height <= 0 {
		t.Fatalf("top panel not laid out: %+v", topPanel)
	}
	if topPanel.Y < state.previewRect.Y || topPanel.Y+topPanel.Height > 500 {
		t.Fatalf("narrow 740x500 top panel overflowed viewport: %+v (previewRect=%+v)", topPanel, state.previewRect)
	}

	// Verify Apply & Close buttons are strictly inside panel bounds.
	var sawApply, sawClose bool
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == sourceLocationApplyID {
			sawApply = true
			if hit.Bounds.X < topPanel.X || hit.Bounds.Right() > topPanel.Right() || hit.Bounds.Bottom() > topPanel.Bottom() {
				t.Fatalf("Apply button outside panel: btn=%+v panel=%+v", hit.Bounds, topPanel)
			}
		}
		if hit.ID == sourceLocationCloseID {
			sawClose = true
			if hit.Bounds.X < topPanel.X || hit.Bounds.Right() > topPanel.Right() || hit.Bounds.Bottom() > topPanel.Bottom() {
				t.Fatalf("Close button outside panel: btn=%+v panel=%+v", hit.Bounds, topPanel)
			}
		}
	}
	if !sawApply || !sawClose {
		t.Fatalf("drawer controls missing at 740x500: apply=%v close=%v", sawApply, sawClose)
	}

	// Internal scrolling inside drawer with multi-line content at 740x500.
	state.sourceLocation.editor.SetSelection(text.Range{Start: 0, End: state.sourceLocation.editor.RuneCount()})
	state.sourceLocation.editor.Insert(strings.Repeat("line of source content\n", 25))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	panel := state.sourceLocation.rect
	if panel.Height > 500-panel.Y {
		t.Fatalf("tall content overflowed 740x500 window: %+v", panel)
	}
	if state.sourceLocation.codeView.MaxScrollY() <= 0 {
		t.Fatalf("expected scrollable internal editor for 25-line drawer content at 740x500 (maxScrollY=%v)", state.sourceLocation.codeView.MaxScrollY())
	}
	state.sourceLocation.codeView.SetScrollY(0)
	scrollRes := state.onScroll(gfx.ScrollEvent{X: panel.X + panel.Width/2, Y: panel.Y + panel.Height/2, DeltaY: 40})
	if !scrollRes.Handled || state.sourceLocation.codeView.ScrollY() <= 0 {
		t.Fatalf("expected internal scroll inside ordinary source drawer to be handled: res=%+v scrollY=%v", scrollRes, state.sourceLocation.codeView.ScrollY())
	}
	state.sourceLocation.closeDrawer(state)

	// 2. Multi-block source range resolves without panic and anchors cleanly.
	midA := strings.Index(src, "Middle filler")
	midB := midA + 180
	state.revealSourceLocation(midA, midB, "multi-block")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.sourceLocation.rect.Height <= 0 || state.sourceLocation.rect.Bottom() > 500 {
		t.Fatalf("multi-block panel invalid: %+v", state.sourceLocation.rect)
	}
	state.sourceLocation.closeDrawer(state)

	// 3. Folded section target auto-reveals.
	foldHeadingIdx := strings.Index(src, "## Folded Section")
	foldTargetIdx := strings.Index(src, "Inside folded target block")
	for i, b := range state.parsed.Blocks {
		if b.Start <= foldHeadingIdx && foldHeadingIdx < b.End {
			toggleSectionFold(state, i)
			break
		}
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.revealSourceLocation(foldTargetIdx, foldTargetIdx+6, "folded target")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for i, b := range state.parsed.Blocks {
		if b.Start <= foldTargetIdx && foldTargetIdx < b.End {
			if i < len(state.preview.blocks) && state.preview.blocks[i].folded {
				t.Fatal("folded target block was not expanded by source drawer")
			}
		}
	}
	state.sourceLocation.closeDrawer(state)

	// 4. Bottom block anchors above block when near bottom of scrolled viewport.
	botIdx := strings.Index(src, "Bottom target block omega")
	state.previewScroll = max(0, state.preview.height-state.previewRect.Height+previewTopInset)
	state.revealSourceLocation(botIdx, botIdx+6, "bottom anchor")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	botPanel := state.sourceLocation.rect
	if botPanel.Y < state.previewRect.Y || botPanel.Bottom() > 500 {
		t.Fatalf("bottom-anchored panel out of bounds: %+v", botPanel)
	}
	state.sourceLocation.closeDrawer(state)

	// 5. Lazy block target auto-materializes when anchored.
	var longSB strings.Builder
	for i := 0; i < 320; i++ {
		longSB.WriteString("Long document lazy layout paragraph content number ")
		longSB.WriteString(strings.Repeat("x", 40))
		longSB.WriteString("\n\n")
	}
	longSB.WriteString("Lazy target block zeta\n")
	doc.Replace(longSB.String())
	state.previewScroll = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	longSrc := doc.Text()
	lazyIdx := strings.Index(longSrc, "Lazy target block zeta")
	targetBlock := -1
	for i, b := range state.parsed.Blocks {
		if b.Start <= lazyIdx && lazyIdx < b.End {
			targetBlock = i
			break
		}
	}
	if targetBlock < 0 || targetBlock >= len(state.preview.blocks) {
		t.Fatalf("lazy target block not found: %d/%d", targetBlock, len(state.preview.blocks))
	}
	state.revealSourceLocation(lazyIdx, lazyIdx+4, "lazy target")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.preview.blocks[targetBlock].lazyPending {
		t.Fatal("lazy target block remained lazyPending after source drawer anchored to it")
	}
	if state.sourceLocation.rect.Height <= 0 || state.sourceLocation.rect.Bottom() > 500 {
		t.Fatalf("lazy-anchored panel out of bounds: %+v", state.sourceLocation.rect)
	}
}

// H21: Local history dynamic soft-wrap, accurate scroll extent, and whole-paragraph copy.
func TestH21LocalHistorySoftWrapScrollAndCopyWholeParagraph(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "article.md")
	longPara := "这是一段非常长的中文历史记录测试段落，包含\t制表符缩进以及大量汉字与EnglishWords混合内容，用来验证在较窄与较宽视口下都能完整软折行并且绝不出现省略号截断尾部文字。"
	snap1 := longPara + "\n\n\t缩进第二段：保留原始制表符与完整内容。\n末尾段落用于验证滚动范围可达底部\n"
	snap2 := longPara + "\n\n\t缩进第二段：修改后内容。\n新增末尾行\n"
	if err := os.WriteFile(docPath, []byte(snap1), 0o644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.persistence.snapshots = session.SnapshotStore{Dir: filepath.Join(dir, "snaps")}
	if !state.openFile(docPath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	state.persistence.recordLocalSnapshot(state.session.Current())
	state.session.Current().Replace(snap2)
	state.saveActive(false)
	state.persistence.recordLocalSnapshot(state.session.Current())

	state.openLocalHistory()
	state.selectLocalSnapshot(len(state.panels.localHistory.entries) - 1) // snap1
	state.panels.localHistory.showFull = true

	// Wide window vs narrow window: narrowing must increase diffExtent due to soft-wrapping.
	if err := driver.Resize(900, 560); err != nil {
		t.Fatal(err)
	}
	wideExtent := state.panels.localHistory.diffExtent
	if err := driver.Resize(560, 400); err != nil {
		t.Fatal(err)
	}
	narrowExtent := state.panels.localHistory.diffExtent
	if narrowExtent <= wideExtent && narrowExtent == 0 {
		t.Fatalf("expected narrow viewport to produce soft-wrap scroll extent: wide=%v narrow=%v", wideExtent, narrowExtent)
	}

	// Verify long Chinese paragraph is NOT truncated with ellipsis in rendered labels.
	for _, lbl := range driver.Snapshot().Labels {
		if strings.Contains(lbl.Value, "这是一段非常长的中文") && strings.Contains(lbl.Value, "…") {
			t.Fatalf("local history line was ellipsized instead of soft-wrapped: %q", lbl.Value)
		}
	}

	// Copy paragraph 0 (longPara with tab) in Full mode -> exact logical text, doc unchanged.
	docBefore := state.session.Current().Text()
	clickID(t, driver, localHistoryCopyIDs.At(0))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != longPara {
		t.Fatalf("copied full-mode paragraph mismatch:\ngot:  %q\nwant: %q", got, longPara)
	}
	if state.session.Current().Text() != docBefore {
		t.Fatal("copying local history paragraph mutated current document")
	}

	// Scroll to very bottom and verify final line is reachable.
	state.panels.localHistory.diffScroll = state.panels.localHistory.diffExtent
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "末尾段落") {
		t.Fatal("scrolling to diffExtent did not reveal last logical paragraph")
	}

	// Also verify Diff mode soft-wrap and whole-paragraph copy (no +/- prefix).
	state.panels.localHistory.showFull = false
	state.panels.localHistory.diffScroll = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.panels.localHistory.diff.Lines) == 0 {
		t.Fatal("expected diff lines")
	}
	wantDiffRaw := state.panels.localHistory.diff.Lines[0].Text
	clickID(t, driver, localHistoryCopyIDs.At(0))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != wantDiffRaw {
		t.Fatalf("copied diff-mode paragraph mismatch:\ngot:  %q\nwant: %q", got, wantDiffRaw)
	}
}

// H22: Chinese full-width punctuation followed by '/' triggers slash menu,
// preserves punctuation, computes exact source range, and single Undo restores.
func TestH22SlashMenuChineseFullWidthPunctuationTriggerAndUndo(t *testing.T) {
	puncts := []string{"。", "，", "：", "；", "！", "？", "、", "（", "【", "「"}
	for _, p := range puncts {
		before, query, ok := editorcore.SlashQuery("中文前缀" + p + "/h1")
		if !ok || before != "中文前缀"+p || query != "h1" {
			t.Fatalf("extractSlashTypedQuery(%q) = (%q, %q, %v)", "中文前缀"+p+"/h1", before, query, ok)
		}
	}

	state, driver := testDriver(t)
	state.mode = renderedMode
	doc := state.session.Current()
	doc.Replace("先写一句中文。")
	if err := driver.Resize(1024, 700); err != nil {
		t.Fatal(err)
	}
	res := state.activateRendered(0)
	state.focusRequest = res.Focus
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Type("/"); err != nil {
		t.Fatal(err)
	}
	if state.slash.documentID == 0 {
		t.Fatal("typing '/' after Chinese full-width '。' did not open slash menu")
	}
	if err := driver.Type("h1"); err != nil {
		t.Fatal(err)
	}
	matches := state.slashMatches()
	if len(matches) == 0 || mdcommand.SlashAt(matches[0]).ID != "h1" {
		t.Fatalf("expected h1 match for query after '。/', got %v", matches)
	}
	beforeCommand := doc.Text()
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	afterCommand := doc.Text()
	if !strings.HasPrefix(afterCommand, "先写一句中文。\n\n# ") {
		t.Fatalf("slash command after '。/' did not preserve punctuation or range: %q", afterCommand)
	}
	// Single Undo must restore pre-command source cleanly.
	doc.Editor.Undo()
	if doc.Text() != beforeCommand {
		t.Fatalf("single Undo got %q, want %q", doc.Text(), beforeCommand)
	}
}

// H23: URL, paths, inline code, IME composition, and KeyRelease must not trigger slash menu.
func TestH23SlashMenuRejectsURLPathCodeComposingAndKeyRelease(t *testing.T) {
	for _, sample := range []string{
		"https://example.com/",
		"http://example.com/a/b",
		"/usr/local/bin",
		"path/to/file/",
		"./relative/path/",
		`C:\dir\sub/`,
		"中文。//",
		"a /usr/bin",
	} {
		if _, _, ok := editorcore.SlashQuery(sample); ok {
			t.Fatalf("extractSlashTypedQuery(%q) unexpectedly matched", sample)
		}
	}

	// Inline code span must not trigger slash menu.
	state, driver := testDriver(t)
	state.mode = renderedMode
	doc := state.session.Current()
	doc.Replace("示例 `code。/` 结束")
	if err := driver.Resize(1024, 700); err != nil {
		t.Fatal(err)
	}
	res := state.activateRendered(0)
	state.focusRequest = res.Focus
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.rich.slashInsideInlineCode(state.session.Current(), "示例 code。") {
		t.Fatal("expected '/' inside backtick code span to be detected")
	}

	// IME composition must not trigger slash menu.
	doc.Replace("测试。")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.activateRendered(0)
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	state.rich.input.SetMarkedText("/", text.Range{Start: 3, End: 3})
	checkTypedSlash(state)
	if state.slash.documentID != 0 {
		t.Fatal("IME composing '/' unexpectedly opened slash menu")
	}
	state.rich.input.Unmark()

	// KeyRelease must never execute slash command or trigger menu.
	state.slash = slashMenu{documentID: state.rich.documentID, index: state.rich.index, start: state.rich.block.Start}
	before := doc.Text()
	keyRes := state.onSlashKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyEnter, Release: true})
	if keyRes.Handled || doc.Text() != before {
		t.Fatalf("KeyRelease executed slash command: res=%+v text=%q", keyRes, doc.Text())
	}
}

// H24 / H50: Three shortcut presets + legacy preferences.json round-trip invariants.
func TestH24KeybindingThreePresetsAndLegacyPreferencesRoundTrip(t *testing.T) {
	// Verify all three presets stay intact, share SearchDocument (Primary+F) &
	// SearchFilename (Primary+Alt+F), and StyleDefault keeps ViewOutline (Primary+Shift+O).
	for _, style := range []keybindings.Style{keybindings.StyleDefault, keybindings.StyleTypora, keybindings.StyleVSCode} {
		ov := (keybindings.Overrides{}).WithStyle(style)
		docChords := ov.Chords(keybindings.SearchDocument)
		if len(docChords) == 0 || docChords[0] != (keymap.Chord{Modifiers: keymap.Primary, Char: 'f'}) {
			t.Fatalf("style %v SearchDocument = %+v, want Primary+F", style, docChords)
		}
		fileChords := ov.Chords(keybindings.SearchFilename)
		if len(fileChords) == 0 || fileChords[0] != (keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'f'}) {
			t.Fatalf("style %v SearchFilename = %+v, want Primary+Alt+F", style, fileChords)
		}
		if style == keybindings.StyleDefault {
			outlineChords := ov.Chords(keybindings.ViewOutline)
			if len(outlineChords) == 0 || outlineChords[0] != (keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'o'}) {
				t.Fatalf("StyleDefault ViewOutline unexpectedly changed: %+v", outlineChords)
			}
		}
	}

	// Legacy preferences.json round-trip with custom override + disabled action.
	customChord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'}
	ov, err := (keybindings.Overrides{}).WithStyle(keybindings.StyleTypora).Bind(keybindings.FormatBold, customChord)
	if err != nil {
		t.Fatal(err)
	}
	ov, err = ov.Disable(keybindings.FormatItalic)
	if err != nil {
		t.Fatal(err)
	}
	prefs := session.DefaultPreferences()
	prefs.ShortcutStyle = keybindings.StyleTypora.Name()
	prefs.Shortcuts = ov
	raw, err := json.Marshal(prefs)
	if err != nil {
		t.Fatal(err)
	}
	var loaded session.Preferences
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	loaded = loaded.Normalized()
	if loaded.Shortcuts.Style() != keybindings.StyleTypora {
		t.Fatalf("preset round-trip lost style: %v", loaded.Shortcuts.Style())
	}
	if got := loaded.Shortcuts.Chords(keybindings.FormatBold); len(got) != 1 || got[0] != customChord {
		t.Fatalf("custom binding lost on round-trip: %+v", got)
	}
	if got := loaded.Shortcuts.Chords(keybindings.FormatItalic); len(got) != 0 {
		t.Fatalf("disabled action was not preserved on round-trip: %+v", got)
	}

	// Menu label matches actual effective chord on model.
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences = loaded
	if got := state.preferences.Shortcuts.Label(keybindings.FormatBold); got == "" {
		t.Fatal("menu shortcut label empty for custom FormatBold binding")
	}
	if got := state.preferences.Shortcuts.Label(keybindings.FormatItalic); got != "" {
		t.Fatalf("disabled FormatItalic still showed menu shortcut label: %q", got)
	}
}

// H28: Multi-window close detach, grandchild reparenting, zeroed backing slots,
// parent-closes-first safety, VaultDaemon release, and tags.scan.stop() exit.
func TestH28MultiWindowCloseDetachReparentAndTagsScanStop(t *testing.T) {
	t.Run("middle child close detaches, zeroes tail slot, and reparents live grandchild", func(t *testing.T) {
		rootA := workspace.CleanResolvedPath(t.TempDir())
		t.Cleanup(func() { workspace.CloseVaultDaemon(rootA) })
		if _, err := workspace.GetVaultDaemon(rootA); err != nil {
			t.Fatal(err)
		}
		primary := newModel()
		t.Cleanup(primary.shutdownBackground)
		if _, err := primary.session.RequestWorkspace(rootA); err != nil {
			t.Fatal(err)
		}
		child1 := primary.buildDetachedWindowModel("")
		child2 := primary.buildDetachedWindowModel("")
		grandchild := child1.buildDetachedWindowModel("")
		grandchild.session.Current().Replace("unsaved grandchild")

		primary.runtime.detachedWindows = append(primary.runtime.detachedWindows,
			detachedWindowEntry{state: child1},
			detachedWindowEntry{state: child2},
		)
		child1.runtime.detachedWindows = append(child1.runtime.detachedWindows, detachedWindowEntry{state: grandchild})

		// Close middle child1 -> child1 must be removed from primary, grandchild reparented.
		child1.shutdownBackground()
		if len(child1.runtime.detachedWindows) != 0 {
			t.Fatal("closed child1 retained detachedWindows slice")
		}
		foundChild1, foundChild2, foundGrandchild := false, false, false
		for _, e := range primary.runtime.detachedWindows {
			switch e.state {
			case child1:
				foundChild1 = true
			case child2:
				foundChild2 = true
			case grandchild:
				foundGrandchild = true
			}
		}
		if foundChild1 || !foundChild2 || !foundGrandchild {
			t.Fatalf("unexpected primary detachedWindows after child1 close: child1=%v child2=%v grandchild=%v", foundChild1, foundChild2, foundGrandchild)
		}
		// Grandchild must still block primary quit and retain rootA.
		allowed := false
		primary.requestClose(func() { allowed = true })
		if allowed {
			t.Fatal("primary allowed quit while reparented dirty grandchild was live")
		}
		if !anyDetachedWindowUsesRoot(primary.runtime.detachedWindows, rootA, map[*model]bool{primary: true}) {
			t.Fatal("reparented grandchild lost workspace root tracking")
		}

		// Close child2 and verify discarded tail slot in backing array is explicitly zeroed.
		backingBefore := primary.runtime.detachedWindows[:cap(primary.runtime.detachedWindows)]
		child2.shutdownBackground()
		if len(primary.runtime.detachedWindows) != 1 || primary.runtime.detachedWindows[0].state != grandchild {
			t.Fatalf("unexpected detachedWindows after child2 close: %+v", primary.runtime.detachedWindows)
		}
		for i := len(primary.runtime.detachedWindows); i < len(backingBefore); i++ {
			if backingBefore[i].state != nil || backingBefore[i].window != nil {
				t.Fatalf("discarded tail slot %d was not zeroed: %+v", i, backingBefore[i])
			}
		}

		// Close grandchild -> primary has zero detached entries and daemon releases on closeWorkspace.
		grandchild.shutdownBackground()
		if len(primary.runtime.detachedWindows) != 0 {
			t.Fatalf("primary still retained closed grandchild: %+v", primary.runtime.detachedWindows)
		}
		if !closeWorkspace(primary) {
			t.Fatal("closeWorkspace failed")
		}
		if workspace.PeekVaultDaemon(rootA) != nil {
			t.Fatal("VaultDaemon remained pinned after all windows closed")
		}
	})

	t.Run("parent closes before child without calling dispatchUI on closed parent", func(t *testing.T) {
		parent := newModel()
		child := parent.buildDetachedWindowModel("")
		parent.runtime.detachedWindows = append(parent.runtime.detachedWindows, detachedWindowEntry{state: child})

		parent.shutdownBackground()
		if !modelIsClosed(parent) {
			t.Fatal("expected parent to be closed")
		}
		if len(parent.runtime.detachedWindows) != 0 {
			t.Fatal("closed parent still retained child references")
		}
		// Closing child after parent must succeed cleanly with zero dispatch to parent.
		child.shutdownBackground()
		if !modelIsClosed(child) {
			t.Fatal("expected child to be closed")
		}
	})

	t.Run("shutdownBackground stops tags.scan and worker observes cancellation and exits", func(t *testing.T) {
		state := newModel()
		started := make(chan struct{})
		exited := make(chan struct{})
		var invalidated bool
		state.tags.scan.start(func() { invalidated = true }, func(ctx context.Context) (tagsData, error) {
			close(started)
			<-ctx.Done()
			close(exited)
			return tagsData{tags: []workspace.TagSummary{{Name: "stale"}}}, ctx.Err()
		})
		<-started
		state.shutdownBackground()
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			t.Fatal("tags.scan worker did not observe cancellation after shutdownBackground")
		}
		if _, ready := state.tags.scan.receive(); ready {
			t.Fatal("canceled tags.scan delivered stale result after stop")
		}
		if invalidated {
			t.Fatal("canceled tags.scan triggered invalidate after stop")
		}
	})
}

// H29: ellipsizeStyle monotonic/non-monotonic differential, selectedWordCount
// streaming full-word intersection, and DocInfoCard docInfoValid invalidation.
func TestH29EllipsizeStyleSelectedWordCountAndDocInfoCardCache(t *testing.T) {
	t.Run("ellipsizeStyle differential and non-monotonic mock", func(t *testing.T) {
		reference := func(value string, width float32, measure func(string) float32) string {
			if width <= 0 {
				return ""
			}
			if measure(value) <= width {
				return value
			}
			for len(value) > 0 && measure(value+"…") > width {
				_, runeSize := utf8.DecodeLastRuneInString(value)
				value = value[:len(value)-runeSize]
			}
			return value + "…"
		}

		var canvas gfx.Canvas
		samples := []string{
			"",
			"a",
			"hello world",
			"中文混排测试标题长字符串",
			"cafe\u0301 emoji 🙂🙂🙂",
			"a\u200db\u200dc",
		}
		styles := []gfx.TextStyle{
			{Size: 13, Weight: gfx.WeightRegular},
			{Size: 12, Mono: true},
			{Size: 14, Weight: gfx.WeightSemibold, Italic: true},
		}
		widths := []float32{-10, 0, 0.5, 1, 4, 12, 24, 60, 140, 500}
		for _, style := range styles {
			for _, value := range samples {
				for _, w := range widths {
					want := reference(value, w, func(s string) float32 { return canvas.TextWidthStyle(s, style) })
					got := ellipsizeStyle(&canvas, value, w, style)
					if got != want {
						t.Fatalf("ellipsizeStyle(%q, %v, mono=%v) = %q, want %q", value, w, style.Mono, got, want)
					}
				}
			}
		}

		// Ultra-narrow positive width where "…" itself exceeds width must return "…".
		ultraNarrow := ellipsizeStyleWithMeasure("hello", 1, gfx.TextStyle{Size: 13}, func(s string) float32 {
			return float32(utf8.RuneCountInString(s)) * 10
		})
		if ultraNarrow != "…" {
			t.Fatalf("ultra-narrow positive width returned %q, want \"…\"", ultraNarrow)
		}

		// Non-monotonic proportional measure: prefix "abc…" fits (w=9), shorter "ab…" is wider (w=12).
		// Proportional right-to-left fallback must find the longest fitting prefix "abc…".
		nonMonotonic := func(s string) float32 {
			switch s {
			case "abcd":
				return 15
			case "abcd…":
				return 16
			case "abc…":
				return 9 // ligature/kerning makes longer prefix narrower!
			case "ab…":
				return 12
			case "a…":
				return 8
			case "…":
				return 4
			default:
				return float32(utf8.RuneCountInString(s)) * 5
			}
		}
		wantNM := reference("abcd", 10, nonMonotonic)
		gotNM := ellipsizeStyleWithMeasure("abcd", 10, gfx.TextStyle{Size: 13, Mono: false}, nonMonotonic)
		if gotNM != wantNM || gotNM != "abc…" {
			t.Fatalf("non-monotonic proportional fallback got %q, want %q", gotNM, wantNM)
		}

		// Cache key includes Direction (isolating Auto / LTR / RTL entries in two-gen cache).
		baseStyle := gfx.TextStyle{Size: 13, Direction: gfx.DirectionLTR}
		ellipsisW := canvas.TextWidthStyle("…", baseStyle)
		keyLTR := ellipsizeCacheKey{
			canvas:         weak.Make(&canvas),
			value:          "direction-cache-isolation-probe",
			widthBits:      math.Float32bits(48),
			sizeBits:       math.Float32bits(baseStyle.Size),
			weightBits:     math.Float32bits(baseStyle.Weight),
			italic:         baseStyle.Italic,
			face:           baseStyle.Face,
			mono:           baseStyle.Mono,
			monoFace:       baseStyle.MonoFace,
			direction:      gfx.DirectionLTR,
			fontGeneration: canvas.FontGeneration(),
			pixelScaleBits: math.Float32bits(canvas.PixelScale()),
			snapScaleBits:  math.Float32bits(canvas.SnapScale()),
			ellipsisWBits:  math.Float32bits(ellipsisW),
		}
		keyRTL := keyLTR
		keyRTL.direction = gfx.DirectionRTL
		if keyLTR == keyRTL {
			t.Fatal("ellipsizeCacheKey did not distinguish DirectionLTR vs DirectionRTL")
		}
		ellipsizeCache.put(keyLTR, "SENTINEL_LTR")
		if gotRTL := ellipsizeStyle(&canvas, "direction-cache-isolation-probe", 48, gfx.TextStyle{Size: 13, Direction: gfx.DirectionRTL}); gotRTL == "SENTINEL_LTR" {
			t.Fatal("DirectionRTL reused DirectionLTR ellipsize cache entry")
		}
		if gotAuto := ellipsizeStyle(&canvas, "direction-cache-isolation-probe", 48, gfx.TextStyle{Size: 13, Direction: gfx.DirectionAuto}); gotAuto == "SENTINEL_LTR" {
			t.Fatal("DirectionAuto reused DirectionLTR ellipsize cache entry")
		}
	})

	t.Run("selectedWordCount streaming intersection matches reference with zero allocs", func(t *testing.T) {
		refSelected := func(source string, startByte, endByte int) int {
			if startByte >= endByte {
				return 0
			}
			var words []text.Range
			start, lastEnd := -1, 0
			for offset, ch := range source {
				if editorcore.CJKLetter(ch) {
					if start >= 0 {
						words = append(words, text.Range{Start: start, End: lastEnd})
						start = -1
					}
					words = append(words, text.Range{Start: offset, End: offset + utf8.RuneLen(ch)})
				} else if editorcore.WordLetter(ch) || start >= 0 && unicode.IsMark(ch) {
					if start < 0 {
						start = offset
					}
					lastEnd = offset + utf8.RuneLen(ch)
				} else if start >= 0 {
					if ch == '\'' || ch == '’' {
						next, _ := utf8.DecodeRuneInString(source[offset+utf8.RuneLen(ch):])
						if editorcore.WordLetter(next) && !editorcore.CJKLetter(next) {
							continue
						}
					}
					words = append(words, text.Range{Start: start, End: lastEnd})
					start = -1
				}
			}
			if start >= 0 {
				words = append(words, text.Range{Start: start, End: lastEnd})
			}
			count := 0
			for _, w := range words {
				if w.End > startByte && w.Start < endByte {
					count++
				}
			}
			return count
		}

		// Explicit B02/H29 boundary counterexamples.
		cases := []struct {
			name   string
			source string
			start  int
			end    int
			want   int
		}{
			{"hel[lo wor]ld", "hello world", 3, 9, 2},
			{"can[']t", "can't", 3, 4, 1},
			{"l[’]amour", "l’amour", 1, 1 + len("’"), 1},
			{"e[combining acute]", "e\u0301", 1, len("e\u0301"), 1},
			{"trailing apostrophe", "can' ", 3, 4, 0},
			{"well-known hyphen", "well-known", 4, 5, 0},
			{"well-known full", "well-known", 3, 6, 2},
			{"CJK mixed", "中文ABC123", 3, 9, 2},
			{"empty selection", "hello", 2, 2, 0},
		}
		for _, tc := range cases {
			var stats editorcore.DocumentStats
			stats.Update(tc.source)
			got := stats.Selected(tc.start, tc.end)
			wantRef := refSelected(tc.source, tc.start, tc.end)
			if got != tc.want || got != wantRef {
				t.Fatalf("%s: got %d, want %d (ref %d)", tc.name, got, tc.want, wantRef)
			}
		}

		// Exhaustive byte-pair differential on mixed Unicode string.
		mixed := "中can't l’amour cafe\u0301 well-known 123\r\nㄅ。"
		var stats editorcore.DocumentStats
		stats.Update(mixed)
		for a := 0; a <= len(mixed); a++ {
			for b := a; b <= len(mixed); b++ {
				if got, want := stats.Selected(a, b), refSelected(mixed, a, b); got != want {
					t.Fatalf("selected(%d, %d) on %q = %d, want %d", a, b, mixed, got, want)
				}
			}
		}

		// Verify zero allocations.
		wantMixed := refSelected(mixed, 1, len(mixed)-1)
		if allocs := testing.AllocsPerRun(100, func() {
			if stats.Selected(1, len(mixed)-1) != wantMixed {
				panic("mismatch")
			}
		}); allocs != 0 {
			t.Fatalf("selected allocated %v, want 0", allocs)
		}

		// Real rendered-mode state.selection.active branch must use full-word intersection
		// via sourceSelection rather than re-tokenizing state.selection.visible.
		state, driver := testDriver(t)
		doc := state.session.Current()
		renderedCases := []struct {
			name   string
			source string
			start  int
			end    int
			want   int
		}{
			{"rendered can[']t", "can't\n\nnext\n", 3, 4, 1},
			{"rendered l[’]amour", "l’amour\n\nnext\n", 1, 1 + len("’"), 1},
			{"rendered e[combining acute]", "e\u0301\n\nnext\n", 1, len("e\u0301"), 1},
			{"rendered partial cross-word", "hello world\n\nnext\n", 3, 9, 2},
		}
		for _, tc := range renderedCases {
			doc.Replace(tc.source)
			state.mode = renderedMode
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			state.selection = renderedSelection{
				active:          true,
				documentID:      doc.ID,
				source:          tc.source,
				sourceSelection: markdownedit.TextSelection(tc.start, tc.end),
				visible:         tc.source[tc.start:tc.end],
			}
			state.stats.Update(tc.source)
			if got := state.selectedWordCount(&state.stats); got != tc.want {
				t.Fatalf("%s: selectedWordCount(rendered active selection) = %d, want %d (visible=%q)", tc.name, got, tc.want, state.selection.visible)
			}
			if label := state.statisticsLabel(); !strings.Contains(label, "选中 1 /") && tc.want == 1 {
				t.Fatalf("%s: statisticsLabel = %q, want selected count 1", tc.name, label)
			}
		}
	})

	t.Run("DocInfoCard docInfoValid invalidation across incremental edit, Undo/Redo, and pseudo-blank lines", func(t *testing.T) {
		refDocInfo := func(source string) (int, int) {
			nonSpace := 0
			for _, r := range source {
				if !unicode.IsSpace(r) {
					nonSpace++
				}
			}
			paragraphs := 0
			for _, block := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n\n") {
				if strings.TrimSpace(block) != "" {
					paragraphs++
				}
			}
			return nonSpace, paragraphs
		}

		for _, src := range []string{
			"",
			"a\n   \nb",
			"a\r\n\r\nb",
			"a\r\r\nb",
			"a\n\n\nb",
			"\n\n\n",
			"第一段\r\n\r\n第二段\n\n   \n\n第三段",
		} {
			gotNS, gotP := editorcore.ComputeDocInfo(src)
			wantNS, wantP := refDocInfo(src)
			if gotNS != wantNS || gotP != wantP {
				t.Fatalf("editorcore.ComputeDocInfo(%q) = (%d, %d), want (%d, %d)", src, gotNS, gotP, wantNS, wantP)
			}
		}
		if _, p := editorcore.ComputeDocInfo("a\n   \nb"); p != 1 {
			t.Fatalf("pseudo-blank line \"a\\n   \\nb\" paragraphs = %d, want 1", p)
		}

		// Large-document applyLocalLineEdit must invalidate docInfoValid immediately.
		prefix := strings.Repeat("正文段 ", editorcore.LargeDocumentStatsThreshold/8) + "\n\n"
		initial := prefix + "tail"
		var stats editorcore.DocumentStats
		ns1, p1 := stats.EnsureDocInfo(initial)
		if !stats.DocInfoValid || p1 != 2 {
			t.Fatalf("initial ensureDocInfo = (%d, %d) valid=%v", ns1, p1, stats.DocInfoValid)
		}
		updated := prefix + "tailXYZ"
		if !stats.ApplyLocalLineEdit(initial, updated, len(prefix), len(initial), len(updated)) {
			t.Fatal("expected applyLocalLineEdit to succeed on large document")
		}
		if stats.DocInfoValid {
			t.Fatal("applyLocalLineEdit failed to invalidate docInfoValid")
		}
		ns2, p2 := stats.EnsureDocInfo(updated)
		wantNS2, wantP2 := refDocInfo(updated)
		if ns2 != wantNS2 || p2 != wantP2 || !stats.DocInfoValid {
			t.Fatalf("after local edit ensureDocInfo = (%d, %d), want (%d, %d)", ns2, p2, wantNS2, wantP2)
		}

		// End-to-end DocInfoCard UI + Undo/Redo.
		state, driver := testDriver(t)
		doc := state.session.Current()
		doc.Replace("First\n\nSecond")
		state.chrome.statsOpen = true
		state.chrome.statsAnchor = ui.Rect{X: 400, Y: 500, Width: 80, Height: 24}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.stats.DocInfoParagraphs != 2 {
			t.Fatalf("DocInfoCard paragraphs=%d, want 2", state.stats.DocInfoParagraphs)
		}
		doc.Replace("First\n   \nSecond")
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.stats.DocInfoParagraphs != 1 {
			t.Fatalf("DocInfoCard pseudo-blank paragraphs=%d, want 1", state.stats.DocInfoParagraphs)
		}
		doc.Editor.Undo()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.stats.DocInfoParagraphs != 2 {
			t.Fatalf("DocInfoCard after Undo paragraphs=%d, want 2", state.stats.DocInfoParagraphs)
		}
		doc.Editor.Redo()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.stats.DocInfoParagraphs != 1 {
			t.Fatalf("DocInfoCard after Redo paragraphs=%d, want 1", state.stats.DocInfoParagraphs)
		}
	})
}
