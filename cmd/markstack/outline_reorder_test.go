package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

func TestOutlineReorderSectionsWithSingleUndo(t *testing.T) {
	state, driver := testDriver(t)
	const initial = "# Doc\n\n## Alpha\nBody A\n\n## Beta\nBody B\n"
	state.session.Current().Replace(initial)
	state.outlinePanel.index(state.session.Current().ID, initial)
	state.outlines = state.outlinePanel.Entries

	// Move section 2 ("## Beta") up above "## Alpha".
	if !state.moveOutlineSection(2, -1) {
		t.Fatal("moveOutlineSection(2, -1) returned false")
	}
	got := state.session.Current().Text()
	betaIdx := strings.Index(got, "## Beta")
	alphaIdx := strings.Index(got, "## Alpha")
	if betaIdx < 0 || alphaIdx < 0 || betaIdx >= alphaIdx {
		t.Fatalf("expected Beta before Alpha after move up, got:\n%s", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if restored := state.session.Current().Text(); restored != initial {
		t.Fatalf("single Undo did not restore original order:\n%s", restored)
	}
}

func outlineRowBounds(t *testing.T, driver *app.Driver, index int) ui.Rect {
	t.Helper()
	target := outlineRows.At(index)
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == target {
			return hit.Bounds
		}
	}
	t.Fatalf("outline row %d not found in hits", index)
	return ui.Rect{}
}

func TestOutlineH41DragDropBeforeAfterIntoWithSingleUndoAndBOMCRLF(t *testing.T) {
	source := "# Ch1\r\nIntro 1\r\n## Sec1A\r\nBody 1A\r\n### Sub1A\r\nDeep 1A\r\n# Ch2\r\nIntro 2"
	originalBytes := append([]byte{0xef, 0xbb, 0xbf}, []byte(source)...)
	path := filepath.Join(t.TempDir(), "h41-outline-drag.md")
	if err := os.WriteFile(path, originalBytes, 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	defer state.shutdownBackground()
	state.openFile(path)
	state.panes.Outline = true
	state.mode = editMode
	if err := driver.Resize(1200, 760); err != nil {
		t.Fatal(err)
	}

	// 1. Drag Sec1A (idx 1, with descendant Sub1A) into middle 40% of Ch2 (idx 3) -> DropInto.
	sec1ARect := outlineRowBounds(t, driver, 1)
	ch2Rect := outlineRowBounds(t, driver, 3)
	if err := driver.Press(sec1ARect.X+12, sec1ARect.Y+sec1ARect.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(ch2Rect.X+12, ch2Rect.Y+ch2Rect.Height*0.5); err != nil {
		t.Fatal(err)
	}
	if state.outlinePanel.drag == nil || !state.outlinePanel.drag.active || !state.outlinePanel.drag.valid {
		t.Fatalf("expected active valid DropInto drag, got %+v", state.outlinePanel.drag)
	}
	if err := driver.Release(ch2Rect.X+12, ch2Rect.Y+ch2Rect.Height*0.5, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}

	wantInto := "# Ch1\r\nIntro 1\r\n# Ch2\r\nIntro 2\r\n## Sec1A\r\nBody 1A\r\n### Sub1A\r\nDeep 1A"
	if got := state.session.Current().Text(); got != wantInto {
		t.Fatalf("DropInto drag mismatch:\ngot:  %q\nwant: %q", got, wantInto)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(wantInto)...)) {
		t.Fatalf("BOM/CRLF not preserved on save after DropInto: err=%v saved=%q", err, saved)
	}
	// Single-step Undo restores exact bytes.
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("single Undo after DropInto mismatch:\ngot:  %q\nwant: %q", got, source)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, originalBytes) {
		t.Fatalf("Undo + Save did not restore exact original BOM/CRLF bytes: err=%v", err)
	}

	// 2. Drag Ch2 (idx 3, at EOF without trailing newline) to top 30% of Ch1 (idx 0) -> DropBefore.
	ch1Rect := outlineRowBounds(t, driver, 0)
	ch2Rect = outlineRowBounds(t, driver, 3)
	if err := driver.Press(ch2Rect.X+12, ch2Rect.Y+ch2Rect.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(ch1Rect.X+12, ch1Rect.Y+3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(ch1Rect.X+12, ch1Rect.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	wantBefore := "# Ch2\r\nIntro 2\r\n# Ch1\r\nIntro 1\r\n## Sec1A\r\nBody 1A\r\n### Sub1A\r\nDeep 1A"
	if got := state.session.Current().Text(); got != wantBefore {
		t.Fatalf("DropBefore drag mismatch:\ngot:  %q\nwant: %q", got, wantBefore)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("single Undo after DropBefore mismatch:\ngot:  %q\nwant: %q", got, source)
	}

	// 3. Dragging Ch1 (idx 0) onto its own descendant Sec1A (idx 1) must be rejected.
	ch1Rect = outlineRowBounds(t, driver, 0)
	sec1ARect = outlineRowBounds(t, driver, 1)
	if err := driver.Press(ch1Rect.X+12, ch1Rect.Y+ch1Rect.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(sec1ARect.X+12, sec1ARect.Y+sec1ARect.Height/2); err != nil {
		t.Fatal(err)
	}
	if state.outlinePanel.drag == nil || state.outlinePanel.drag.valid {
		t.Fatalf("expected invalid drag onto descendant, got %+v", state.outlinePanel.drag)
	}
	if err := driver.Release(sec1ARect.X+12, sec1ARect.Y+sec1ARect.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("invalid descendant drop mutated source: %q", got)
	}

	// 4. Preserve and migrate both outline tree fold and document body fold across drag move.
	state.outlinePanel.Folded[state.outlinePanel.Entries[1].Anchor] = true
	state.outlinePanel.IndexDirty = true
	if !toggleSectionFold(state, 1) {
		t.Fatal("failed to fold Sec1A body")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	sec1ARect = outlineRowBounds(t, driver, 1)
	ch2Rect = outlineRowBounds(t, driver, 3)
	if err := driver.Press(sec1ARect.X+12, sec1ARect.Y+sec1ARect.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(ch2Rect.X+12, ch2Rect.Y+ch2Rect.Height*0.5); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(ch2Rect.X+12, ch2Rect.Y+ch2Rect.Height*0.5, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	// After moving Sec1A into Ch2: entries are [0:Ch1, 1:Ch2, 2:Sec1A, 3:Sub1A].
	if len(state.outlinePanel.Entries) != 4 || state.outlinePanel.Entries[2].Title != "Sec1A" {
		t.Fatalf("unexpected entries after folded move: %+v", state.outlinePanel.Entries)
	}
	if !state.outlinePanel.Folded[state.outlinePanel.Entries[2].Anchor] {
		t.Fatalf("outline tree fold was not migrated to moved Sec1A: %+v", state.outlinePanel.Folded)
	}
	v := syncLongDocument(state)
	if v == nil || !slices.Contains(v.position.Folded, state.outlinePanel.Entries[2].Start) {
		t.Fatalf("document body fold was not migrated to moved Sec1A (start=%d): folded=%v", state.outlinePanel.Entries[2].Start, v.position.Folded)
	}
}

func TestOutlineH42SubtreePromoteDemoteAndGestureArbitration(t *testing.T) {
	t.Run("TabAndShiftTabSubtreeShiftWithSetextAndBoundaryReject", func(t *testing.T) {
		state, driver := testDriver(t)
		defer state.shutdownBackground()
		initial := "## A\nBody A\n### A1\nBody A1\n#### A1a\nBody A1a\n## B\nBody B\n"
		state.session.Current().Replace(initial)
		state.panes.Outline = true
		state.mode = editMode
		if err := driver.Resize(1200, 760); err != nil {
			t.Fatal(err)
		}

		// Shift+Tab promotes H2->H3->H4 to H1->H2->H3.
		res := state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierShift, Target: outlineRows.At(0)})
		if !res.Handled {
			t.Fatal("Shift+Tab on outline row was not handled")
		}
		wantProm := "# A\nBody A\n## A1\nBody A1\n### A1a\nBody A1a\n## B\nBody B\n"
		if got := state.session.Current().Text(); got != wantProm {
			t.Fatalf("Shift+Tab promote mismatch:\ngot:\n%s\nwant:\n%s", got, wantProm)
		}

		// Promoting H1 root again must be atomically rejected.
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierShift, Target: outlineRows.At(0)})
		if got := state.session.Current().Text(); got != wantProm {
			t.Fatalf("H1 boundary promote unexpectedly mutated source:\n%s", got)
		}

		// Undo back to H2->H3->H4, then Tab demotes to H3->H4->H5.
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != initial {
			t.Fatalf("single Undo after promote failed:\n%s", got)
		}
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Target: outlineRows.At(0)})
		wantDem := "### A\nBody A\n#### A1\nBody A1\n##### A1a\nBody A1a\n## B\nBody B\n"
		if got := state.session.Current().Text(); got != wantDem {
			t.Fatalf("Tab demote mismatch:\ngot:\n%s\nwant:\n%s", got, wantDem)
		}

		// Another Tab shifts to H4->H5->H6; one more must be atomically rejected (descendant would exceed H6).
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Target: outlineRows.At(0)})
		wantH6 := "#### A\nBody A\n##### A1\nBody A1\n###### A1a\nBody A1a\n## B\nBody B\n"
		if got := state.session.Current().Text(); got != wantH6 {
			t.Fatalf("second Tab demote mismatch:\ngot:\n%s\nwant:\n%s", got, wantH6)
		}
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Target: outlineRows.At(0)})
		if got := state.session.Current().Text(); got != wantH6 {
			t.Fatalf("H6 boundary demote unexpectedly mutated source:\n%s", got)
		}

		// Setext H2 converts cleanly to ATX on Demote.
		setextSrc := "Setext Title\n------------\nBody\n### Child\nChild body\n"
		state.session.Current().Replace(setextSrc)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Target: outlineRows.At(0)})
		wantSetextDem := "### Setext Title\nBody\n#### Child\nChild body\n"
		if got := state.session.Current().Text(); got != wantSetextDem {
			t.Fatalf("Setext demote mismatch:\ngot:\n%s\nwant:\n%s", got, wantSetextDem)
		}
	})

	t.Run("GestureArbitration_Under6pxKeepsPeek_Over6pxCancelsPeekAndReorders_EscCancels", func(t *testing.T) {
		state, driver := testDriver(t)
		defer state.shutdownBackground()
		src := "# Alpha\n" + strings.Repeat("正文内容。\n", 10) + "# Beta\nBody B\n# Gamma\nBody C\n"
		state.session.Current().Replace(src)
		state.panes.Outline = true
		state.mode = editMode
		if err := driver.Resize(1200, 760); err != nil {
			t.Fatal(err)
		}

		// Sub-6px movement keeps 350ms long-press section peek and does NOT reorder.
		alphaRect := outlineRowBounds(t, driver, 0)
		startX, startY := alphaRect.X+12, alphaRect.Y+alphaRect.Height/2
		if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(startX, startY+4); err != nil {
			t.Fatal(err)
		}
		if state.outlinePanel.drag != nil && state.outlinePanel.drag.active {
			t.Fatal("4px move prematurely activated outline drag")
		}
		if err := driver.Advance(450 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if !state.outlinePanel.peek.longPress {
			t.Fatal("sub-6px press did not preserve 350ms long-press section peek")
		}
		if err := driver.Release(startX, startY+4, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != src {
			t.Fatalf("sub-6px gesture unexpectedly reordered source:\n%s", got)
		}

		// >=6px drag cancels active section peek and completes reorder on release.
		gammaRect := outlineRowBounds(t, driver, 2)
		gx, gy := gammaRect.X+12, gammaRect.Y+gammaRect.Height/2
		if err := driver.Press(gx, gy, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Advance(450 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if !state.outlinePanel.peek.longPress {
			t.Fatal("expected long-press peek before drag threshold")
		}
		if err := driver.Move(alphaRect.X+12, alphaRect.Y+3); err != nil {
			t.Fatal(err)
		}
		if state.outlinePanel.drag == nil || !state.outlinePanel.drag.active {
			t.Fatal(">=6px drag did not activate")
		}
		if state.outlinePanel.peek.longPress || state.outlinePanel.peek.summary != "" {
			t.Fatalf(">=6px drag did not cancel section peek: %+v", state.outlinePanel.peek)
		}
		if err := driver.Release(alphaRect.X+12, alphaRect.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(state.session.Current().Text(), "# Gamma\n") {
			t.Fatalf("expected Gamma moved before Alpha, got:\n%s", state.session.Current().Text())
		}

		// Escape cancels active drag without mutating document.
		beforeEsc := state.session.Current().Text()
		row0 := outlineRowBounds(t, driver, 0)
		row2 := outlineRowBounds(t, driver, 2)
		if err := driver.Press(row0.X+12, row0.Y+row0.Height/2, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(row2.X+12, row2.Y+row2.Height-3); err != nil {
			t.Fatal(err)
		}
		if state.outlinePanel.drag == nil || !state.outlinePanel.drag.active {
			t.Fatal("expected active drag before Escape")
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if state.outlinePanel.drag != nil {
			t.Fatal("Escape did not cancel outline drag")
		}
		if err := driver.Release(row2.X+12, row2.Y+row2.Height-3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != beforeEsc {
			t.Fatal("Escape-canceled drag mutated source")
		}
	})

	t.Run("BlockedDuringIMECompositionAndReadOnlyAndFilteredOutline", func(t *testing.T) {
		state, driver := testDriver(t)
		defer state.shutdownBackground()
		src := "## Alpha\nBody A\n## Beta\nBody B\n"
		state.session.Current().Replace(src)
		state.panes.Outline = true
		state.mode = editMode
		if err := driver.Resize(1200, 760); err != nil {
			t.Fatal(err)
		}

		// IME composition blocks both drag and Tab/Shift+Tab shift.
		clickID(t, driver, sourceID)
		if err := driver.Compose("ni"); err != nil {
			t.Fatal(err)
		}
		row0 := outlineRowBounds(t, driver, 0)
		row1 := outlineRowBounds(t, driver, 1)
		if err := driver.Press(row1.X+12, row1.Y+row1.Height/2, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(row0.X+12, row0.Y+3); err != nil {
			t.Fatal(err)
		}
		if err := driver.Release(row0.X+12, row0.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Target: outlineRows.At(0)})
		if state.session.Current().Editor.CommittedString() != src {
			t.Fatalf("IME composition did not block outline reorder/shift: %q", state.session.Current().Editor.CommittedString())
		}
		if _, composing := state.session.Current().Editor.Composition(); !composing {
			t.Fatal("outline attempt discarded pending IME composition")
		}
		state.session.Current().Editor.CancelComposition()

		// Filtered outline blocks drag and Tab/Shift+Tab shift.
		state.outlinePanel.filter = text.NewEditor("Beta")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		state.onKey(gfx.KeyEvent{Key: gfx.KeyTab, Target: outlineRows.At(1)})
		if state.session.Current().Text() != src {
			t.Fatal("filtered outline did not block subtree shift")
		}
		state.outlinePanel.filter = text.NewEditor("")
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}

		// ReadOnly document blocks drag and Tab/Shift+Tab shift.
		roPath := filepath.Join(t.TempDir(), "readonly.md")
		prefix := src + strings.Repeat("正文内容。\n", 6000)
		if err := os.WriteFile(roPath, []byte(prefix), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(roPath, workspace.MaxDocumentSize+128); err != nil {
			t.Fatal(err)
		}
		state.openFile(roPath)
		roBefore := state.session.Current().Text()
		if !state.session.Current().ReadOnly() {
			t.Fatal("expected truncated large markdown file to open ReadOnly")
		}
		if state.outlinePanel.canDragReorder(state) {
			t.Fatal("ReadOnly document allowed canDragReorder")
		}
		if state.outlinePanel.shiftSubtree(state, 0, 1) {
			t.Fatal("ReadOnly document allowed subtree shift")
		}
		if state.moveOutlineSection(1, -1) {
			t.Fatal("ReadOnly document allowed section move")
		}
		if state.session.Current().Text() != roBefore {
			t.Fatal("ReadOnly document was mutated")
		}
	})
}

func TestWelcomeGuideOpensShowcaseDocument(t *testing.T) {
	state, _ := testDriver(t)
	state.openWelcomeGuide()
	cur := state.session.Current()
	if cur == nil {
		t.Fatal("expected welcome guide tab")
	}
	text := cur.Text()
	for _, needle := range []string{"MarkStack", "stateDiagram-v2", "pie", "```go", "> [!TIP]"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("welcome guide missing %q", needle)
		}
	}
	if state.mode != renderedMode {
		t.Fatalf("expected renderedMode, got %v", state.mode)
	}
}

func TestImageInspectorCopiesPath(t *testing.T) {
	state, driver := testDriver(t)
	state.openImageInspectorBitmap(state.session.Current(), markdownPreviewImage{
		bitmap: func() gfx.Bitmap {
			b, _ := decodeRichImage(imagePNG(t, 4, 4))
			return b
		}(),
		alt: "demo",
	})
	state.media.imageInspector.ref.Destination = "assets/demo.png"
	state.copyInspectorImagePath()
	if got := driver.Clipboard(); got != "assets/demo.png" {
		t.Fatalf("clipboard path = %q, want assets/demo.png", got)
	}
}
