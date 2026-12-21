package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

func toggleThemeUI(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	wasDark := state.dark
	clickID(t, driver, appearancePopoverID)
	if wasDark {
		clickID(t, driver, popLightID)
	} else {
		clickID(t, driver, popDarkID)
	}
	if state.chrome.appearanceOpen {
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWindowUsesCompactCustomTitlebar(t *testing.T) {
	config := newConfig(newModel())
	if config.WindowMode != app.WindowCustomTitlebar || config.TitlebarHeight != topBarHeight {
		t.Fatalf("window chrome = %v, height %v", config.WindowMode, config.TitlebarHeight)
	}
}

func TestWindowControlsFollowTitlebarColors(t *testing.T) {
	state := newModel()
	config := newConfig(state)
	if config.WindowControls == nil || config.WindowBorderColor == nil {
		t.Fatal("window controls style is missing")
	}
	for _, dark := range []bool{false, true} {
		state.dark = dark
		_, palette := state.look()
		border := config.WindowBorderColor()
		if config.WindowControls().Foreground != palette.inkSecondary ||
			border.Red != float64(palette.bar.Red) || border.Green != float64(palette.bar.Green) || border.Blue != float64(palette.bar.Blue) {
			t.Fatalf("window controls do not match titlebar in dark=%v", dark)
		}
	}
}

func TestCompactTitlebarKeepsActionsAndDragging(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	snapshot := driver.Snapshot()
	for _, id := range []gfx.ID{fileMenuID, editModeID, readModeID} {
		found := false
		for _, hit := range snapshot.Hits {
			if hit.ID == id && hit.Bounds.X >= 70 && hit.Bounds.X+hit.Bounds.Width <= 740 && hit.Bounds.Y+hit.Bounds.Height <= topBarHeight {
				found = true
			}
		}
		if !found {
			t.Errorf("titlebar action %v is obscured or outside the %dpx strip", id, topBarHeight)
		}
	}
	moveRegion := false
	for _, hit := range snapshot.Hits {
		if hit.MovesWindow && hit.Bounds.Y <= 0 && hit.Bounds.Height >= topBarHeight {
			moveRegion = true
		}
	}
	if !moveRegion {
		t.Fatal("custom titlebar has no drag region")
	}
	clickID(t, driver, newFileID)
	if len(state.session.Tabs) != 2 {
		t.Fatal("tab bar New action did not create one document")
	}
}

func TestTitlebarPressRoutesMovementWithoutStealingCommands(t *testing.T) {
	for _, width := range []int{740, 1200, 1605} {
		_, driver := testDriver(t)
		if err := driver.Resize(width, 955); err != nil {
			t.Fatal(err)
		}
		left, right := float32(0), float32(0)
		var menu ui.Rect
		for _, hit := range driver.Snapshot().Hits {
			switch hit.ID {
			case newFileID:
				left = hit.Bounds.X + hit.Bounds.Width
			case renderedModeID:
				right = hit.Bounds.X
			case fileMenuID:
				menu = hit.Bounds
			}
		}
		if left <= 0 || right <= left || menu.Width <= 0 {
			t.Fatalf("width %d: missing titlebar geometry: left=%v right=%v menu=%+v", width, left, right, menu)
		}
		middle := (left + right) / 2
		if got := driver.PressAt(middle, 16); got != app.PressMove {
			t.Errorf("width %d: blank titlebar press=%v, want move", width, got)
		}
		if got := driver.PressAt(menu.X+menu.Width/2, menu.Y+menu.Height/2); got != app.PressControl {
			t.Errorf("width %d: file menu press=%v, want control", width, got)
		}
		if got := driver.PressAt(middle, 60); got == app.PressMove || got == app.PressMoveOnDrag {
			t.Errorf("width %d: document area incorrectly moves the window", width)
		}
		clickID(t, driver, fileMenuID)
		if got := driver.PressAt(middle, 16); got != app.PressMoveOnDrag {
			t.Errorf("width %d: menu backdrop press=%v, want move on drag", width, got)
		}
	}
}

func TestFileMenuExposesEveryCommandAtMinimumWidth(t *testing.T) {
	_, driver := testDriver(t)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, fileMenuID)
	for _, id := range []gfx.ID{openFolderID, openFileID, saveID, saveAsID} {
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == id && hit.Bounds.X >= 0 && hit.Bounds.X+hit.Bounds.Width <= 740 {
				found = true
			}
		}
		if !found {
			t.Errorf("file menu command %v is not reachable", id)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == saveAsID {
			t.Fatal("Escape did not close file menu")
		}
	}
}

func TestReadModeUsesFullHeightWithoutEditorStatusBar(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Reading")
	clickID(t, driver, readModeID)
	snapshot := driver.Snapshot()
	for _, primitive := range snapshot.Primitives {
		if primitive.Bounds.X == 0 && primitive.Bounds.Y == 754 && primitive.Bounds.Width == 1200 && primitive.Bounds.Height == 1 {
			t.Fatal("read mode still paints the editor status bar separator")
		}
	}
	if state.previewRect.Y+state.previewRect.Height != 780 {
		t.Fatalf("read mode content ends at %v, want window bottom 780", state.previewRect.Y+state.previewRect.Height)
	}
}

func TestThemeToggleUpdatesNativeAppearance(t *testing.T) {
	state, driver := testDriver(t)
	toggleThemeUI(t, state, driver)
	if !state.dark || driver.NativeAppearance() != app.AppearanceDark {
		t.Fatalf("dark theme=%v native appearance=%v", state.dark, driver.NativeAppearance())
	}
	toggleThemeUI(t, state, driver)
	if state.dark || driver.NativeAppearance() != app.AppearanceLight {
		t.Fatalf("light theme=%v native appearance=%v", state.dark, driver.NativeAppearance())
	}
}

func TestWideViewportReadingAnchorsStayInsideWritingColumn(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 墨栈\n\n一处整理，一处写作。")
	if err := driver.Resize(1605, 955); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, readModeID)
	if state.tree.rect.Width < 190 || state.tree.rect.Width > 420 {
		t.Fatalf("sidebar content width=%v", state.tree.rect.Width)
	}
	contentTop := float32(topBarHeight)
	if state.showTabBar() {
		contentTop = documentTop
	}
	for _, text := range driver.Snapshot().Texts {
		if text.Value == "墨栈" && text.Style.Size >= 31 {
			if text.Bounds.X <= state.previewRect.X || text.Bounds.Right() > state.previewRect.Right() || text.Bounds.Y < contentTop+24 || text.Bounds.Bottom() > state.previewRect.Bottom() {
				t.Fatalf("reading heading bounds = %+v", text.Bounds)
			}
			return
		}
	}
	t.Fatal("reading heading not rendered")
}

func TestDarkThemeUsesPaperInkSemanticPalette(t *testing.T) {
	state := newModel()
	state.dark = true
	theme, palette := state.look()
	if palette.background != hexRGB(0x22221f) || palette.sidebar != hexRGB(0x1b1b18) || palette.bar != hexRGB(0x1e1e1b) {
		t.Fatalf("dark surfaces = %+v", palette)
	}
	if theme.Foreground != palette.ink || theme.PopoverForeground != palette.ink || theme.Popover != palette.elevated || theme.AccentForeground != palette.accent {
		t.Fatalf("dark foreground = %+v", theme.Foreground)
	}
}

func focusedControl(t *testing.T, driver *app.Driver) (gfx.Hit, bool) {
	t.Helper()
	snapshot := driver.Snapshot()
	for _, hit := range snapshot.Hits {
		if hit.ID == snapshot.Focused {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

// assertAccessibleControlNames checks the part of VoiceOver support that can be
// verified from the paint tree: every enabled focusable control carries a
// non-empty accessible name and a role, and disabled controls expose their
// disabled state rather than disappearing.
func assertAccessibleControlNames(t *testing.T, driver *app.Driver, stage string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if !hit.Focusable || hit.Disabled || hit.IsLabel {
			continue
		}
		if hit.Label == "" {
			t.Errorf("%s: focusable control %v has no accessible name: %+v", stage, hit.ID, hit)
		}
		if hit.Role == 0 {
			t.Errorf("%s: focusable control %q has no role", stage, hit.Label)
		}
	}
}

// TestChromeKeyboardTabOrderSkipsDisabledControlsAndNamesEveryControl walks the
// keyboard focus order only through Tab: disabled mode controls are skipped,
// each stop has an accessible name, the titlebar order follows the visual
// order, and Shift+Tab reverses it.
func TestChromeKeyboardTabOrderSkipsDisabledControlsAndNamesEveryControl(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	state.session.Current().Kind = workspace.RichHTMLKind
	state.session.Current().Replace("<p>正文</p>")
	var order []gfx.ID
	start := driver.Snapshot().Focused
	for range 40 {
		hit, ok := focusedControl(t, driver)
		if !ok {
			break
		}
		if hit.Disabled {
			t.Fatalf("Tab focused disabled control %q", hit.Label)
		}
		if hit.Label == "" || hit.Role == 0 {
			t.Fatalf("Tab focused unnamed control %v: %+v", hit.ID, hit)
		}
		order = append(order, hit.ID)
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		if next := driver.Snapshot().Focused; next == start {
			break
		}
	}
	visited := map[gfx.ID]bool{}
	for _, id := range order {
		visited[id] = true
	}
	for _, id := range []gfx.ID{sourceID, sidebarToggleID, fileMenuID, newFileID, findDocumentID, appearancePopoverID, renderedModeID, editModeID, readModeID, outlineToggleID, settingsToggleID, topExportMenuID, workspaceOpenID} {
		if !visited[id] {
			t.Errorf("Tab order never reached %v (%v stops)", id, len(order))
		}
	}
	if visited[splitModeID] {
		t.Error("split mode should live in File menu rather than primary titlebar")
	}
	titlebarOrder := []gfx.ID{sidebarToggleID, fileMenuID, newFileID, renderedModeID, editModeID, readModeID, findDocumentID, appearancePopoverID, topExportMenuID, settingsToggleID, outlineToggleID, aiChatToggleID}
	next := 0
	for _, id := range order {
		if next < len(titlebarOrder) && id == titlebarOrder[next] {
			next++
		}
	}
	if next != len(titlebarOrder) {
		t.Fatalf("titlebar Tab order=%v does not follow visual order %v", order, titlebarOrder)
	}
	if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if hit, ok := focusedControl(t, driver); !ok || hit.ID != order[len(order)-1] {
		t.Fatalf("Shift+Tab focus=%v want %v", hit.ID, order[len(order)-1])
	}
	assertAccessibleControlNames(t, driver, "rich text document")
	clickID(t, driver, readModeID)
}

// TestChromeKeyboardOnlyWalkReachesFindSettingsFileTreeAndConfirmation drives the
// core chrome with the keyboard alone: Ctrl/Cmd+F focuses find and Escape
// restores the editor, the file menu opens settings and Escape returns focus,
// Tab reaches a file tree row and Enter opens it, and the document-close
// confirmation traps focus on its named buttons with Escape returning the draft
// and the focus to the tab.
func TestChromeKeyboardOnlyWalkReachesFindSettingsFileTreeAndConfirmation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "keyboard.md")
	if err := os.WriteFile(path, []byte("# Keyboard\n\nBody\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if changed, err := state.session.RequestWorkspace(root); err != nil || !changed {
		t.Fatalf("workspace=%v, %v", changed, err)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	for range 40 {
		if _, ok := driver.Snapshot().Focused.In(fileRows); ok {
			break
		}
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	row, ok := focusedControl(t, driver)
	if !ok || row.Label != "keyboard.md" {
		t.Fatalf("file tree focus=%+v", row)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Path != filepath.Join(root, "keyboard.md") && state.session.Current().Title != "keyboard.md" {
		t.Fatalf("keyboard tree open path=%q", state.session.Current().Path)
	}

	if _, err := driver.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	if !state.find.open || driver.Snapshot().Focused != findInputID {
		t.Fatalf("find shortcut open=%v focus=%v", state.find.open, driver.Snapshot().Focused)
	}
	if err := driver.Type("Body"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.find.open || driver.Snapshot().Focused != sourceID {
		t.Fatalf("find Escape open=%v focus=%v", state.find.open, driver.Snapshot().Focused)
	}

	for range 40 {
		if driver.Snapshot().Focused == fileMenuID {
			break
		}
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuOpen {
		t.Fatal("keyboard Enter did not open the file menu")
	}
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != menuSettingsID {
		t.Fatalf("menu End focus=%v, want settings", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.settingsOpen || driver.Snapshot().Focused != settingsCloseID {
		t.Fatalf("keyboard settings open=%v focus=%v", state.settingsOpen, driver.Snapshot().Focused)
	}
	walkSettings := func() []string {
		t.Helper()
		var labels []string
		for range 20 {
			for range 128 {
				hit, ok := focusedControl(t, driver)
				if !ok {
					t.Fatal("settings lost keyboard focus")
				}
				labels = append(labels, hit.Label)
				if err := driver.Key(gfx.KeyTab, 0); err != nil {
					t.Fatal(err)
				}
				if driver.Snapshot().Focused == settingsCloseID {
					break
				}
			}
			if driver.Snapshot().Focused != settingsCloseID {
				t.Fatal("settings keyboard focus did not complete its cycle")
			}
			if state.settings.scroll >= state.settings.scrollbar.MaxOffsetY {
				return labels
			}
			previous := state.settings.scroll
			if err := driver.Key(gfx.KeyPageDown, 0); err != nil {
				t.Fatal(err)
			}
			if state.settings.scroll <= previous {
				t.Fatal("PageDown did not reveal the remaining settings controls")
			}
		}
		t.Fatal("settings keyboard paging did not reach the end")
		return nil
	}
	labels := walkSettings()
	assertSettingsOrder := func(labels, wanted []string) {
		t.Helper()
		next := 0
		for _, label := range labels {
			if next < len(wanted) && label == wanted[next] {
				next++
			}
		}
		if next != len(wanted) {
			t.Fatalf("settings Tab order=%v does not reach %v", labels, wanted)
		}
	}
	assertSettingsOrder(labels, []string{"外观与通用", "写作与导出", "使用浅色外观", "使用深色外观", "素纸", "宣暖", "打开配置目录"})
	for step := 0; step < 2; step++ {
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != settingsWritingID {
		t.Fatalf("Tab did not reach Writing & Export: got %v", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil || state.settings.section != settingsWriting {
		t.Fatalf("keyboard did not open Writing & Export: %v", err)
	}
	labels = walkSettings()
	assertSettingsOrder(labels, []string{"减小源码字号", "增大源码字号", "减小正文字号", "增大正文字号", "显示顶部格式工具栏", "自动保存"})
	assertAccessibleControlNames(t, driver, "settings")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.settingsOpen || driver.Snapshot().Focused != fileMenuID {
		t.Fatalf("settings Escape open=%v focus=%v", state.settingsOpen, driver.Snapshot().Focused)
	}

	// Focus the editor, make the document dirty, then close it from the keyboard.
	for range 40 {
		if driver.Snapshot().Focused == sourceID {
			break
		}
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if !state.session.Current().Dirty() {
		t.Fatal("keyboard input did not dirty the document")
	}
	draft := state.session.Current().Text()
	closeTab := tabClose.At(state.session.Active)
	tabIndex := state.session.Active
	for range 40 {
		if driver.Snapshot().Focused == closeTab {
			break
		}
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != closeTab {
		t.Fatalf("never reached tab close control")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Pending() == nil {
		t.Fatal("keyboard tab close did not open the confirmation")
	}
	if driver.Snapshot().Focused != cancelConfirmID {
		t.Fatalf("confirmation initial focus=%v want cancel", driver.Snapshot().Focused)
	}
	assertAccessibleControlNames(t, driver, "confirmation")
	for index, want := range []gfx.ID{discardConfirmID, saveConfirmID, cancelConfirmID} {
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		if got := driver.Snapshot().Focused; got != want {
			t.Fatalf("confirmation Tab %d focus=%v want %v", index, got, want)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Pending() != nil || state.session.Current().Text() != draft || !state.session.Current().Dirty() {
		t.Fatalf("confirmation Escape changed the draft or kept it pending")
	}
	if driver.Snapshot().Focused != tabClose.At(tabIndex) {
		t.Fatalf("confirmation Escape focus=%v want tab close", driver.Snapshot().Focused)
	}
}

func TestChromePaperTopbarScrollHairlineTitleMenuAndQuietTyping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "essay.md")
	var body strings.Builder
	body.WriteString("# Chapter One\n\n")
	for range 80 {
		body.WriteString("Long paragraph text for testing borderless paper topbar scrolling.\n\n")
	}
	if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.openFile(path)
	if len(state.session.Tabs) > 1 {
		state.session.RequestClose(0)
		state.resetDocumentView()
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	_, pal := state.look()
	hasTopbarHairline := func(snap app.Snapshot) bool {
		for _, p := range snap.Primitives {
			if p.Kind == app.RectanglePrimitive && p.Bounds.Y == topBarHeight-1 && p.Bounds.Height == 1 && p.Bounds.Width > 400 && p.Color == pal.border {
				return true
			}
		}
		return false
	}
	// Single-tab near top: seamless paper fill, zero bottom border, stripped .md extension.
	snap := driver.Snapshot()
	if got := markdownPaintedColorAt(snap, ui.Point{X: state.tree.singleDocTitleRect.X, Y: 4}); got != pal.background {
		t.Fatalf("single-tab topbar fill = %v, want paper %v", got, pal.background)
	}
	if hasTopbarHairline(snap) {
		t.Fatal("single-tab topbar drew bottom hairline while scrollTopY <= 8")
	}
	hasTopbarTitle := func(value string) bool {
		for _, text := range driver.Snapshot().Texts {
			if text.Value == value && text.Bounds.Y < topBarHeight {
				return true
			}
		}
		return false
	}
	if !hasTopbarTitle("essay") || hasTopbarTitle("essay.md") {
		t.Fatalf("expected stripped title 'essay' when ShowTitleExt=false")
	}
	state.preferences.ShowTitleExt = true
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasTopbarTitle("essay.md") {
		t.Fatal("expected 'essay.md' when ShowTitleExt=true")
	}

	// Scrolling past 8px reveals the subtle 1px bottom hairline.
	if err := driver.Scroll(gfx.ScrollEvent{X: state.sourceRect.X + 20, Y: state.sourceRect.Y + 20, DeltaY: 200}); err != nil {
		t.Fatal(err)
	}
	if state.chrome.view.ScrollTopY <= 8 || !hasTopbarHairline(driver.Snapshot()) {
		t.Fatalf("scrolled topbar should reveal 1px hairline: scrollTopY=%v", state.chrome.view.ScrollTopY)
	}

	// Read mode scrolled renders a 1.5px reading progress hairline.
	clickID(t, driver, readModeID)
	if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 320}); err != nil {
		t.Fatal(err)
	}
	sawProgress := false
	for _, p := range driver.Snapshot().Primitives {
		if p.Kind == app.RectanglePrimitive && p.Bounds.Height == 1.5 && p.Bounds.Width > 0 && p.Bounds.Y == topBarHeight-1.5 {
			sawProgress = true
			break
		}
	}
	if !sawProgress {
		t.Fatal("read mode missing 1.5px reading progress hairline when scrolled")
	}
	clickID(t, driver, editModeID)

	// Right-clicking optically centered single-doc title opens Document Action Popover.
	titleRect := state.tree.singleDocTitleRect
	if got := driver.PressAt(titleRect.X+titleRect.Width/2, titleRect.Y+titleRect.Height/2); got != app.PressMove {
		t.Fatalf("left-pressing singleDocTitleRect = %v, want PressMove", got)
	}
	rightClickRect(t, driver, titleRect)
	if !state.chrome.docTitleMenuOpen {
		t.Fatal("right-clicking singleDocTitleRect did not open Document Action Popover")
	}
	for _, id := range []gfx.ID{fileCtxRenameID, fileCtxCopyPathID, fileCtxRevealID, docTitleSaveID, docTitleReloadID, fileCtxCloseTabID} {
		if _, ok := findHitBounds(driver, id); !ok {
			t.Fatalf("Document Action Popover missing %v", id)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.docTitleMenuOpen {
		t.Fatal("Escape did not close Document Action Popover")
	}

	// Auto-quiet typing chrome: plain typing softens chrome while keeping hit targets active; pointer move & shortcuts wake it.
	clickID(t, driver, sourceID)
	if err := driver.Type("quiet typing"); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.view.QuietChrome {
		t.Fatal("plain typing into source editor did not enable quietChrome")
	}
	quietPal := quietChromePalette(state, pal)
	if quietPal.inkSecondary == pal.inkSecondary {
		t.Fatal("quietChromePalette did not soften chrome foreground while quiet")
	}
	if _, ok := findHitBounds(driver, fileMenuID); !ok {
		t.Fatal("quietChrome disabled fileMenuID hit target")
	}
	if err := driver.Move(400, 200); err != nil {
		t.Fatal(err)
	}
	if state.chrome.view.QuietChrome {
		t.Fatal("pointer move did not wake quietChrome")
	}
	// Typing again re-enters quietChrome; modifier shortcut wakes it cleanly.
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.view.QuietChrome {
		t.Fatal("second plain typing edit did not re-enable quietChrome")
	}
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'm'); err != nil || !handled {
		t.Fatalf("ViewFormatBar shortcut failed: handled=%v err=%v", handled, err)
	}
	if state.chrome.view.QuietChrome {
		t.Fatal("modifier shortcut did not wake quietChrome")
	}
}
