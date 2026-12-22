package main

import (
	"runtime"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func findHitBounds(driver *app.Driver, id gfx.ID) (gfx.Hit, bool) {
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func TestWindowsFileMenuFlushLeftTightHeightAndBrandMark(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.chrome.nativeMenuActive = false
	state.chrome.sidebarWidth = 240
	leadingInset, trailingInset := float32(0), float32(138)
	var canvas gfx.Canvas
	if engine := app.PlatformTextEngine(); engine != nil {
		canvas.SetTextEngine(engine)
	}
	config := newConfig(state)
	paint := config.Paint
	config.Paint = func(c *gfx.Canvas, size gfx.Size) {
		c.SetTitlebarInsets(leadingInset, trailingInset)
		paint(c, size)
	}
	driver, err := app.NewDriver(config, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)

	for _, vp := range []struct{ w, h int }{{1200, 780}, {1600, 960}} {
		if err := driver.Resize(vp.w, vp.h); err != nil {
			t.Fatal(err)
		}
		if !hasText(driver, "墨栈 MarkStack") {
			t.Fatalf("vp=%dx%d: expected Windows/Linux top-left brand label when leading inset is 0", vp.w, vp.h)
		}
		fileBtn, ok := findHitBounds(driver, fileMenuID)
		if !ok {
			t.Fatalf("vp=%dx%d: fileMenuID missing", vp.w, vp.h)
		}
		clickID(t, driver, fileMenuID)
		firstHit, ok := findHitBounds(driver, menuNewID)
		if !ok {
			t.Fatalf("vp=%dx%d: menuNewID missing", vp.w, vp.h)
		}
		lastHit, ok := findHitBounds(driver, menuSettingsID)
		if !ok {
			t.Fatalf("vp=%dx%d: menuSettingsID missing", vp.w, vp.h)
		}
		if firstHit.Bounds.X < fileBtn.Bounds.X {
			t.Fatalf("vp=%dx%d: file menu juts left past trigger button: item.X=%v trigger.X=%v", vp.w, vp.h, firstHit.Bounds.X, fileBtn.Bounds.X)
		}
		// Ensure dynamic height hugs its last item (no huge ~200px blank bottom area).
		menuSpan := (lastHit.Bounds.Y + lastHit.Bounds.Height) - (topBarHeight + 4)
		theme, pal := state.look()
		theme.Metrics.FontSizeM = state.preferences.UISize(12.5)
		_, measuredH, _ := measureFileMenuWithExtra(&canvas, theme, state.menuCtrl().buildFileMenuEntries(), pal, 248, 336, 26, 18, float32(vp.h-topBarHeight-12), 32, true)
		if gap := measuredH - menuSpan; gap < 0 || gap > 16 {
			t.Fatalf("vp=%dx%d: unexpected bottom gap in File menu: measuredH=%v span=%v gap=%v", vp.w, vp.h, measuredH, menuSpan, gap)
		}
		for _, id := range []gfx.ID{menuDailyNoteID, noteTemplateID, proposalTemplateID, openFileID, openFolderID, recentMenuID, saveID, saveAsID, menuHistoryID, splitModeID, mediaMenuID, menuVaultHealthID, menuSettingsID} {
			if _, ok := findHitBounds(driver, id); !ok {
				t.Fatalf("vp=%dx%d: expected File menu entry %v", vp.w, vp.h, id)
			}
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}

	// macOS leading traffic-light inset hides the sidebar brand mark so traffic lights stay clear.
	leadingInset, trailingInset = 70, 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "墨栈 MarkStack") {
		t.Fatal("expected macOS leading inset to omit Windows/Linux sidebar brand label")
	}

	// Compact minimum viewport keeps core File menu items reachable without clipping.
	leadingInset, trailingInset = 0, 138
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, fileMenuID)
	for _, id := range []gfx.ID{menuNewID, openFileID, openFolderID, recentMenuID, saveID, splitModeID, menuSettingsID} {
		hit, ok := findHitBounds(driver, id)
		if !ok {
			t.Fatalf("740x500: expected File menu entry %v to remain visible", id)
		}
		if hit.Bounds.Y+hit.Bounds.Height > 500 {
			t.Fatalf("740x500: File menu entry %v clipped below viewport: %+v", id, hit.Bounds)
		}
	}
}

func TestWindowsFileMenuSubmenusAndLabsGating(t *testing.T) {
	ws := t.TempDir()
	state, driver := testDriver(t)
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// Single-level File menu exposes inline quick templates without flyout submenus.
	clickID(t, driver, fileMenuID)
	for _, id := range []gfx.ID{menuNewID, menuDailyNoteID, noteTemplateID, proposalTemplateID, splitModeID, menuSettingsID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("expected File menu entry %v", id)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.fileMenuOpen || driver.Snapshot().Focused != fileMenuID {
		t.Fatalf("Escape should dismiss File menu and return focus: open=%v focus=%v", state.chrome.fileMenuOpen, driver.Snapshot().Focused)
	}

	// 288px Visual Export & Publish Card: 3 top side-by-side tiles + single-level publish rows + 3 rich-copy chips.
	clickID(t, driver, topExportMenuID)
	if w := state.chrome.fileMenuRect.Width; w < 280 || w > 320 {
		t.Fatalf("Visual Export Card width = %v, want ~288", w)
	}
	pdfTile, okPDF := findHitBounds(driver, topExportPDFID)
	docxTile, okDOCX := findHitBounds(driver, topExportDOCXID)
	htmlTile, okHTML := findHitBounds(driver, topExportHTMLID)
	if !okPDF || !okDOCX || !okHTML {
		t.Fatalf("missing top export tiles: pdf=%v docx=%v html=%v", okPDF, okDOCX, okHTML)
	}
	if pdfTile.Bounds.Y != docxTile.Bounds.Y || docxTile.Bounds.Y != htmlTile.Bounds.Y ||
		pdfTile.Bounds.X+pdfTile.Bounds.Width > docxTile.Bounds.X || docxTile.Bounds.X+docxTile.Bounds.Width > htmlTile.Bounds.X {
		t.Fatalf("export tiles should sit side-by-side without overlap: pdf=%+v docx=%+v html=%+v", pdfTile.Bounds, docxTile.Bounds, htmlTile.Bounds)
	}
	for _, id := range []gfx.ID{
		topExportPNGID, topExportShareCardID, topExportBinderID,
		topExportWeChatID, topExportZhihuID, topExportRichGenericID, topExportRichHTMLID,
		menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID,
		topExportTOCID, topExportSettingsID,
	} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("expected export card entry %v", id)
		}
	}
	if _, ok := findHitBounds(driver, topExportImportCSVID); ok {
		t.Fatal("topExportImportCSVID should stay hidden when CSVGrid lab is disabled")
	}

	// Selecting a rich copy style chip updates preference and keeps Export Card open.
	clickID(t, driver, menuRichStyleBlueID)
	if state.preferences.RichCopyTheme != "wechat-blue" || !state.chrome.fileMenuOpen || !state.chrome.topExportOpen {
		t.Fatalf("rich copy style click failed: theme=%q open=%v export=%v", state.preferences.RichCopyTheme, state.chrome.fileMenuOpen, state.chrome.topExportOpen)
	}

	// Enabling CSVGrid lab reveals CSV import inside Export Card.
	state.preferences.Labs.CSVGrid = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(driver, topExportImportCSVID); !ok {
		t.Fatal("topExportImportCSVID missing when CSVGrid lab is enabled")
	}

	// Windows-only file association entry must be wired into in-window File menu.
	hasAssoc := false
	for _, entry := range state.menuCtrl().buildFileMenuEntries() {
		if entry.option.ID == menuFileAssocID {
			hasAssoc = true
			break
		}
	}
	if want := runtime.GOOS == "windows"; hasAssoc != want {
		t.Fatalf("menuFileAssocID present=%v, want %v on %s", hasAssoc, want, runtime.GOOS)
	}
}

func TestInWindowSixMenusParityAndNoOverlap(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.chrome.nativeMenuActive = false
	state.chrome.sidebarWidth = 240
	var canvas gfx.Canvas
	if engine := app.PlatformTextEngine(); engine != nil {
		canvas.SetTextEngine(engine)
	}
	config := newConfig(state)
	paint := config.Paint
	config.Paint = func(c *gfx.Canvas, size gfx.Size) {
		c.SetTitlebarInsets(0, 138)
		paint(c, size)
	}
	driver, err := app.NewDriver(config, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)

	// Unified clean cross-platform topbar omits legacy 5 text menu buttons even when nativeMenuActive == false.
	topbarIDs := []gfx.ID{fileMenuID, newFileID, tabClose.At(0), renderedModeID, editModeID, readModeID, findDocumentID, appearancePopoverID, topExportMenuID, settingsToggleID, outlineToggleID, aiChatToggleID}
	for _, width := range []int{740, 900, 1200} {
		if err := driver.Resize(width, 720); err != nil {
			t.Fatal(err)
		}
		for _, removed := range []gfx.ID{paragraphMenuID, formatMenuID, viewMenuID, themeMenuID, helpMenuID} {
			if _, ok := findHitBounds(driver, removed); ok {
				t.Fatalf("width %d: legacy text menu button %v should not clutter unified topbar", width, removed)
			}
		}
		var prev ui.Rect
		for i, id := range topbarIDs {
			hit, ok := findHitBounds(driver, id)
			if !ok {
				t.Fatalf("width %d: topbar control %v missing", width, id)
			}
			if hit.Bounds.X+hit.Bounds.Width > float32(width)-138 {
				t.Fatalf("width %d: topbar control %v collides with Windows caption inset: %+v", width, id, hit.Bounds)
			}
			if i > 0 && prev.X+prev.Width > hit.Bounds.X {
				t.Fatalf("width %d: control %d overlaps %d: %+v vs %+v", width, i-1, i, prev, hit.Bounds)
			}
			prev = hit.Bounds
		}
	}

	// Paragraph, Format, View, Theme (8 paired), and Help option lists remain synced with commandRegistry.
	for _, idx := range []int{31, 32} {
		found := false
		for _, item := range state.menuCtrl().paragraphMenuItems() {
			if item.option.ID == paragraphItems.At(idx) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("paragraph menu missing index %d", idx)
		}
	}
	sawPasteMD := false
	for _, item := range state.menuCtrl().inlineFormatMenuItems() {
		if item.option.ID == inlineFormatItems.At(13) {
			sawPasteMD = true
			break
		}
	}
	if !sawPasteMD {
		t.Fatal("format menu missing Paste as Markdown")
	}

	hasViewIdx := func(idx int) bool {
		for _, item := range state.menuCtrl().viewMenuOptions() {
			if item.option.ID == viewMenuItems.At(idx) {
				return true
			}
		}
		return false
	}
	if hasViewIdx(15) || hasViewIdx(16) {
		t.Fatal("View menu leaked Labs items while disabled")
	}
	for _, idx := range []int{14, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28} {
		if !hasViewIdx(idx) {
			t.Fatalf("View menu missing synced item index %d", idx)
		}
	}
	state.preferences.Labs.Graph = true
	state.preferences.Labs.GhostText = true
	if !hasViewIdx(15) || !hasViewIdx(16) {
		t.Fatal("View menu missing Graph / GhostText items when Labs enabled")
	}

	if got := len(state.menuCtrl().helpMenuOptions()); got < 4 {
		t.Fatalf("helpMenuOptions len = %d, want >= 4", got)
	}

	// Top Export card includes format tiles, publish presets & binder
	clickID(t, driver, topExportMenuID)
	for _, id := range []gfx.ID{topExportPDFID, topExportDOCXID, topExportHTMLID, topExportBinderID, topExportWeChatID, topExportZhihuID, topExportRichGenericID, topExportRichHTMLID, topExportTOCID, topExportSettingsID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("top export card missing entry %v", id)
		}
	}
}
