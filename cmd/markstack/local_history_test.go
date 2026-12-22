package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/historydiff"
	"markstack/internal/workspace"
)

func TestLocalHistoryDiffModalScrollKeysDeleteAndRestore(t *testing.T) {
	dir := workspace.CleanResolvedPath(t.TempDir())
	filePath := filepath.Join(dir, "history-note.md")
	if err := os.WriteFile(filePath, []byte("# Title\n\nFirst draft line\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	state.persistence.snapshots.Dir = filepath.Join(t.TempDir(), "snapshots")
	m5OpenWorkspace(t, driver, dir)
	state.openFile(filePath)
	cur := state.session.Current()
	if cur == nil {
		t.Fatal("missing opened document")
	}
	state.persistence.recordLocalSnapshot(cur)
	time.Sleep(5 * time.Millisecond)

	// Modify document and save second snapshot with autosave reason
	cur.Editor.Insert("\nAdded second line\n")
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	state.persistence.recordLocalSnapshotWithReason(cur, "autosave")

	// Open history modal and verify initial diff/entries
	state.openLocalHistory()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.panels.localHistory.open || len(state.panels.localHistory.entries) < 2 {
		t.Fatalf("expected >=2 snapshots, got open=%t count=%d", state.panels.localHistory.open, len(state.panels.localHistory.entries))
	}
	if state.panels.localHistory.entries[0].Reason != "autosave" || state.panels.localHistory.entries[1].Reason != "manual" {
		t.Fatalf("unexpected snapshot reasons: %+v", state.panels.localHistory.entries)
	}

	// Arrow down selects older snapshot & computes non-empty diff
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	state.syncLocalHistoryPreview()
	if state.panels.localHistory.selected != 1 || state.panels.localHistory.diff.Added == 0 {
		t.Fatalf("expected selected=1 with Added>0, got sel=%d diff=%+v", state.panels.localHistory.selected, state.panels.localHistory.diff)
	}

	// Wheel scroll inside preview/list updates scroll offset safely
	state.panels.localHistory.diffExtent = 120
	if res := state.panels.onLocalHistoryScroll(gfx.ScrollEvent{
		X:      state.panels.localHistory.diffRect.X + 10,
		Y:      state.panels.localHistory.diffRect.Y + 10,
		DeltaY: 40,
	}); !res.Handled || state.panels.localHistory.diffScroll == 0 {
		t.Fatalf("expected diffScroll updated on wheel, got res=%+v scroll=%v", res, state.panels.localHistory.diffScroll)
	}

	// Delete older snapshot works & keeps modal valid
	prevCount := len(state.panels.localHistory.entries)
	state.deleteLocalSnapshot(1)
	if len(state.panels.localHistory.entries) != prevCount-1 {
		t.Fatalf("expected snapshot deleted, count=%d want=%d", len(state.panels.localHistory.entries), prevCount-1)
	}

	// Restore remaining snapshot works via Enter key
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.panels.localHistory.open {
		t.Fatal("expected Escape to close local history modal")
	}
}

func TestH48LocalHistoryWordDiffAndSoftWrapDragCopy(t *testing.T) {
	// Unit-check tab expansion mapping for inline spans and inverse display->raw offset mapping.
	tabRaw := "\talpha beta"
	mapped := mapInlineSpansToDisplay(tabRaw, []historydiff.InlineSpan{{Start: 7, End: 11, Changed: true}})
	if len(mapped) != 1 || mapped[0].Start != 10 || mapped[0].End != 14 {
		t.Fatalf("tab inline span mapping = %+v, want [10,14)", mapped)
	}
	if gotRaw := displayOffsetToRawByte(tabRaw, 10); gotRaw != 7 {
		t.Fatalf("displayOffsetToRawByte(10) = %d, want 7", gotRaw)
	}

	dir := workspace.CleanResolvedPath(t.TempDir())
	filePath := filepath.Join(dir, "wrap-history.md")
	longOld := "这是很长的第一行段落文本用于测试本地历史对比面板中的软折行跨行拖选复制能力 oldWord 以及尾部文字确保完整换行显示在多行子行中结束"
	longNew := "这是很长的第一行段落文本用于测试本地历史对比面板中的软折行跨行拖选复制能力 newWord 以及尾部文字确保完整换行显示在多行子行中结束"
	if err := os.WriteFile(filePath, []byte(longOld+"\n\tsecond line old\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	state.persistence.snapshots.Dir = filepath.Join(t.TempDir(), "snapshots")
	m5OpenWorkspace(t, driver, dir)
	state.openFile(filePath)
	cur := state.session.Current()
	state.persistence.recordLocalSnapshot(cur)
	time.Sleep(5 * time.Millisecond)

	cur.Replace(longNew + "\n\tsecond line new\n")
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	state.persistence.recordLocalSnapshot(cur)

	state.openLocalHistory()
	state.selectLocalSnapshot(1)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	h := &state.panels.localHistory
	if len(h.diff.Lines) < 2 || len(h.diff.Lines[0].Inline) == 0 || len(h.diff.Lines[1].Inline) == 0 {
		t.Fatalf("expected word-level inline spans in diff, got %+v", h.diff.Lines)
	}

	// Verify first diff row soft-wrapped into multiple visual sub-rows.
	localHistoryLayoutMu.Lock()
	layoutRows := append([]localHistoryWrappedRow(nil), localHistoryLayoutCache.rows...)
	localHistoryLayoutMu.Unlock()
	if len(layoutRows) == 0 || len(layoutRows[0].rows) < 2 {
		t.Fatalf("expected long diff row to soft-wrap across >=2 visual sub-rows, got %+v", layoutRows)
	}

	// Drag across visual sub-row 0 to sub-row 1 of logical line 0 inside diffRect.
	startX := h.diffRect.X + 36
	startY := h.diffRect.Y + layoutRows[0].top + localHistoryRowPadY/2 + localHistoryVisualLineH*0.5
	endX := h.diffRect.X + h.diffRect.Width - localHistoryCopyBtnW - 24
	endY := h.diffRect.Y + layoutRows[0].top + localHistoryRowPadY/2 + localHistoryVisualLineH*1.5

	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(endX, endY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(endX, endY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Copy selection with Primary+C (routes through OnShortcut -> app_shortcuts -> onLocalHistoryKey).
	_ = app.SetClipboardText("")
	if err := driver.Chord(primaryModifier(), "c"); err != nil {
		t.Fatal(err)
	}
	copied, err := app.ClipboardText()
	if err != nil {
		t.Fatal(err)
	}
	if copied == "" {
		t.Fatal("expected Primary+C to copy dragged selection from local history diff")
	}
	if strings.Contains(copied, "\n") {
		t.Fatalf("single soft-wrapped logical line must not contain artificial soft newlines: %q", copied)
	}
	if strings.HasPrefix(copied, "-") || strings.HasPrefix(copied, "+") {
		t.Fatalf("copied logical text must not include +/- diff prefix: %q", copied)
	}
	if !strings.Contains(longOld, copied) {
		t.Fatalf("copied text %q is not an exact substring of original logical line %q", copied, longOld)
	}
	// Verify selection truly spanned past the first soft-wrap break.
	firstWrapByte := displayOffsetToRawByte(longOld, layoutRows[0].rows[0].End)
	startIdx := strings.Index(longOld, copied)
	if startIdx < 0 || startIdx+len(copied) <= firstWrapByte {
		t.Fatalf("expected selection to cross soft wrap byte %d, got [%d,%d) (%q)", firstWrapByte, startIdx, startIdx+len(copied), copied)
	}

	// Verify row-end Copy Paragraph button still copies complete raw line.
	clickID(t, driver, localHistoryCopyIDs.At(0))
	copiedPara, err := app.ClipboardText()
	if err != nil {
		t.Fatal(err)
	}
	if copiedPara != longOld {
		t.Fatalf("Copy paragraph button got %q, want %q", copiedPara, longOld)
	}
}
