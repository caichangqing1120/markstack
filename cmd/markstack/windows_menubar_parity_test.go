package main

import (
	"os"
	"path/filepath"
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
		lastHit, ok := findHitBounds(driver, menuCheckUpdatesID)
		if !ok {
			t.Fatalf("vp=%dx%d: menuCheckUpdatesID missing", vp.w, vp.h)
		}
		if firstHit.Bounds.X < fileBtn.Bounds.X {
			t.Fatalf("vp=%dx%d: file menu juts left past trigger button: item.X=%v trigger.X=%v", vp.w, vp.h, firstHit.Bounds.X, fileBtn.Bounds.X)
		}
		// Ensure dynamic height hugs its last item (no huge ~200px blank bottom area).
		menuSpan := (lastHit.Bounds.Y + lastHit.Bounds.Height) - (topBarHeight + 4)
		theme, _ := state.look()
		theme.Metrics.FontSizeM = state.uiSize(13)
		_, measuredH, _ := measureFileMenu(&canvas, theme, state.menuCtrl().buildFileMenuEntries(), 240, 340, 26, 17, float32(vp.h-topBarHeight-12))
		if gap := measuredH - menuSpan; gap < 0 || gap > 16 {
			t.Fatalf("vp=%dx%d: unexpected bottom gap in File menu: measuredH=%v span=%v gap=%v", vp.w, vp.h, measuredH, menuSpan, gap)
		}
		for _, id := range []gfx.ID{menuDailyNoteID, menuTemplatesSubID, recentMenuID, menuMoreExportSubID, menuVaultHealthID, menuSettingsID, menuLabsID, menuCheckUpdatesID} {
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
	for _, id := range []gfx.ID{menuNewID, openFolderID, recentMenuID, saveID, menuExportPDFID, menuSettingsID} {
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
	tplDir := filepath.Join(ws, ".markstack", "templates")
	if err := os.MkdirAll(tplDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "weekly.md"), []byte("# Weekly"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	if changed, err := state.session.RequestWorkspace(ws); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	// Templates & Daily submenu
	clickID(t, driver, fileMenuID)
	clickID(t, driver, menuTemplatesSubID)
	for _, id := range []gfx.ID{menuDailyTemplateID, menuWelcomeID, menuWorkspaceTemplates.At(0)} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("expected templates submenu entry %v", id)
		}
	}
	// Escape closes only the submenu first.
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() || driver.Snapshot().Focused != menuTemplatesSubID {
		t.Fatalf("Escape should dismiss only submenu: open=%v sub=%v focus=%v", state.chrome.fileMenuOpen, state.chrome.fileMenuSub, driver.Snapshot().Focused)
	}

	// More Export & Publish submenu (CSV Grid lab OFF)
	clickID(t, driver, menuMoreExportSubID)
	for _, id := range []gfx.ID{
		menuManuscriptBinderID, menuExportPNGID, menuExportShareCardID,
		menuCopyWeChatID, menuCopyZhihuID, menuCopyRichGenericID, menuCopyRichHTMLID,
		menuRichStyleClassicID, menuRichStyleBlueID, menuRichStyleEditorialID, menuRichStyleDarkID,
		menuPDFTOCID,
	} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("expected export submenu entry %v", id)
		}
	}
	if _, ok := findHitBounds(driver, menuImportCSVID); ok {
		t.Fatal("menuImportCSVID should stay hidden when CSVGrid lab is disabled")
	}

	// Selecting a rich copy style updates preference and keeps submenu open.
	clickID(t, driver, menuRichStyleBlueID)
	if state.preferences.RichCopyTheme != "wechat-blue" || !state.chrome.fileMenuOpen {
		t.Fatalf("rich copy style click failed: theme=%q open=%v", state.preferences.RichCopyTheme, state.chrome.fileMenuOpen)
	}

	// ArrowLeft dismisses submenu back to its trigger row.
	if err := driver.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuOpen || state.chrome.fileMenuSub.IsAnyOpen() || driver.Snapshot().Focused != menuMoreExportSubID {
		t.Fatalf("Left arrow should dismiss submenu: open=%v sub=%v focus=%v", state.chrome.fileMenuOpen, state.chrome.fileMenuSub, driver.Snapshot().Focused)
	}

	// ArrowRight re-opens submenu; enabling CSVGrid lab reveals CSV import.
	state.preferences.Labs.CSVGrid = true
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuSub.IsOpen(menuMoreExportSubID) {
		t.Fatal("Right arrow did not reopen export submenu")
	}
	if _, ok := findHitBounds(driver, menuImportCSVID); !ok {
		t.Fatal("menuImportCSVID missing when CSVGrid lab is enabled")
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

	menuIDs := []gfx.ID{fileMenuID, paragraphMenuID, formatMenuID, viewMenuID, themeMenuID, helpMenuID}
	for _, width := range []int{740, 900, 1200} {
		if err := driver.Resize(width, 720); err != nil {
			t.Fatal(err)
		}
		var prev ui.Rect
		for i, id := range menuIDs {
			hit, ok := findHitBounds(driver, id)
			if !ok {
				t.Fatalf("width %d: menu %v missing", width, id)
			}
			if i > 0 && prev.X+prev.Width > hit.Bounds.X {
				t.Fatalf("width %d: menu %d overlaps %d: %+v vs %+v", width, i-1, i, prev, hit.Bounds)
			}
			prev = hit.Bounds
		}
	}

	// Paragraph additions: Mermaid Flowchart, Mermaid Sequence, Quick Insert
	clickID(t, driver, paragraphMenuID)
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
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// Format addition: Paste as Markdown
	clickID(t, driver, formatMenuID)
	if _, ok := findHitBounds(driver, inlineFormatItems.At(13)); !ok {
		t.Fatal("format menu missing Paste as Markdown")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// View Labs gating: Graph (15) & GhostText (16) hidden off, shown on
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

	// Help menu items
	clickID(t, driver, helpMenuID)
	for idx := range 4 {
		if _, ok := findHitBounds(driver, helpMenuItems.At(idx)); !ok {
			t.Fatalf("Help menu missing item %d", idx)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	// Top Export menu includes publish presets & binder
	clickID(t, driver, topExportMenuID)
	for _, id := range []gfx.ID{topExportPDFID, topExportDOCXID, topExportBinderID, topExportWeChatID, topExportZhihuID, topExportRichGenericID, topExportRichHTMLID, topExportTOCID, topExportSettingsID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("top export menu missing entry %v", id)
		}
	}
}
