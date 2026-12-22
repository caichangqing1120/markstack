package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/keybindings"
	"markstack/internal/publication"
	"markstack/internal/session"
)

func TestRedesignAppearancePopoverControls(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.session.Current().Replace("# 墨栈\n\n一段用于测试的外观正文。\n")
	clickID(t, driver, renderedModeID)

	clickID(t, driver, appearancePopoverID)
	if !state.chrome.appearanceOpen {
		t.Fatal("appearance popover did not open")
	}

	// Switch to dark mode & Pine workbench theme (4th slot in 2x4 builtinThemeFamilies grid)
	clickID(t, driver, popDarkID)
	clickID(t, driver, popThemeSwatches.At(3)) // pine
	clickID(t, driver, topFontIncreaseID)
	clickID(t, driver, popLineRelaxedID)
	clickID(t, driver, popWidthWideID)
	clickID(t, driver, popTypewriterToggleID)
	clickID(t, driver, popFocusToggleID)
	clickID(t, driver, popFormatBarToggleID)

	if !state.dark || state.preferences.ReadingTheme != "pine" || float32(state.preferences.ReadingSize) != 18 ||
		state.preferences.LineSpacing != "relaxed" || state.preferences.EditorWidth != "wide" ||
		!state.preferences.TypewriterMode || !state.preferences.FocusMode || state.preferences.HideFormatBar {
		t.Fatalf("appearance popover preferences did not apply: dark=%v prefs=%+v", state.dark, state.preferences)
	}

	// Verify whole-workbench theme tints sidebar differently from default paper theme
	_, basePalette := state.look()
	state.preferences.ReadingTheme = "paper"
	_, stdPalette := state.look()
	if basePalette.sidebar == stdPalette.sidebar {
		t.Fatal("curated reading theme did not subtly harmonize sidebar chrome")
	}

	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.appearanceOpen {
		t.Fatal("Escape did not dismiss appearance popover")
	}
}

func TestRedesignSmartSingleTabAndAlwaysShowTabsPreference(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if state.showTabBar() || m3HasHit(driver, tabRows.At(0)) {
		t.Fatal("single-document tab bar should auto-collapse by default")
	}
	if !m3HasHit(driver, tabClose.At(0)) || !m3HasHit(driver, newFileID) {
		t.Fatal("single-document close or new-doc control missing from topbar")
	}

	// Opening a second document expands the tab bar
	clickID(t, driver, newFileID)
	if !state.showTabBar() || !m3HasHit(driver, tabRows.At(0)) || !m3HasHit(driver, tabRows.At(1)) {
		t.Fatal("multi-document tab bar did not appear")
	}

	// Closing the second document auto-collapses it again
	clickID(t, driver, tabClose.At(1))
	if state.showTabBar() || m3HasHit(driver, tabRows.At(0)) {
		t.Fatal("tab bar did not re-collapse back to single-document mode")
	}

	// Enabling AlwaysShowTabs in Settings keeps the tab bar visible even with 1 tab
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, alwaysShowTabsID)
	clickID(t, driver, settingsCloseID)
	if !state.preferences.AlwaysShowTabs || !state.showTabBar() || !m3HasHit(driver, tabRows.At(0)) {
		t.Fatal("AlwaysShowTabs preference did not keep single-document tab bar visible")
	}
	loaded, err := store.Load()
	if err != nil || !loaded.AlwaysShowTabs {
		t.Fatalf("AlwaysShowTabs did not persist: %+v %v", loaded, err)
	}
}

func TestRedesignStatusBarStatsPopoverAndActiveModeChips(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 标题\n\n你好世界 hello world\n\n第二段落文本。\n")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Open & inspect document stats popover from status bar
	clickID(t, driver, statusStatsID)
	if !state.chrome.statsOpen || !hasText(driver, "文档统计") || !hasText(driver, "预计阅读") {
		t.Fatal("status stats popover did not display detailed statistics")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.statsOpen {
		t.Fatal("Escape did not dismiss stats popover")
	}

	// v1.2.7 default HideFormatBar == true starts collapsed with quiet restore chip in footer.
	if !state.preferences.HideFormatBar || !m3HasHit(driver, statusFormatRestoreID) {
		t.Fatal("default hidden toolbar should surface restore chip in status bar")
	}
	clickID(t, driver, statusFormatRestoreID)
	if state.preferences.HideFormatBar || state.chrome.formatBarRect.Height == 0 {
		t.Fatal("status restore chip did not restore formatting toolbar")
	}
	// Collapse toolbar via collapse button and toggle via Primary+Shift+M (ViewFormatBar).
	clickID(t, driver, formatCollapseID)
	if !state.preferences.HideFormatBar || !m3HasHit(driver, statusFormatRestoreID) {
		t.Fatal("toolbar collapse did not surface restore chip in status bar")
	}
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'm'); err != nil || !handled || state.preferences.HideFormatBar {
		t.Fatalf("ViewFormatBar shortcut did not show toolbar: handled=%v err=%v hidden=%v", handled, err, state.preferences.HideFormatBar)
	}
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'm'); err != nil || !handled || !state.preferences.HideFormatBar {
		t.Fatalf("ViewFormatBar shortcut did not hide toolbar: handled=%v err=%v hidden=%v", handled, err, state.preferences.HideFormatBar)
	}

	// Active Focus / Typewriter mode chips appear only when enabled and toggle off on click
	state.toggleWritingMode(true)
	state.toggleWritingMode(false)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !m3HasHit(driver, statusTypewriterChipID) || !m3HasHit(driver, statusFocusChipID) {
		t.Fatal("active writing mode chips missing from status bar")
	}
	clickID(t, driver, statusFocusChipID)
	clickID(t, driver, statusTypewriterChipID)
	if state.preferences.FocusMode || state.preferences.TypewriterMode {
		t.Fatal("clicking writing mode chips did not disable modes")
	}
}

func TestRedesignFriendlyUpdateErrorSummary(t *testing.T) {
	state := newModel()
	state.preferences.Language = "zh-CN"
	cases := []struct {
		raw      string
		wantPart string
	}{
		{`update: Get "https://github.com/example/releases": dial tcp: lookup github.com: no such host`, "无法连接更新服务器"},
		{`update: Get "https://github.com/example": context deadline exceeded (Client.Timeout)`, "连接更新服务器超时"},
		{`update: Get "https://github.com/example": x509: certificate signed by unknown authority`, "无法连接更新服务器"},
		{`update: unexpected status 503 Service Unavailable`, "检查或下载更新失败"},
	}
	for _, tc := range cases {
		state.updates.Err = errors.New(tc.raw)
		title, detail := state.updates.ErrorSummary(state.effectiveLocale())
		if !strings.Contains(title, tc.wantPart) || strings.Contains(title, "https://") || detail == "" {
			t.Errorf("summary for %q = (%q, %q), want friendly message containing %q without raw URL", tc.raw, title, detail, tc.wantPart)
		}
	}
}

func TestRedesignNativeMenuBarStructure(t *testing.T) {
	state := newModel()
	for _, lang := range []string{"zh-CN", "en"} {
		state.preferences.Language = lang
		menus := state.menuCtrl().buildNativeMenus()
		if len(menus) != 6 {
			t.Fatalf("lang=%s native menus=%d, want 6", lang, len(menus))
		}
		for _, m := range menus {
			if m.Title == "" || len(m.Items) == 0 {
				t.Fatalf("lang=%s empty native menu: %+v", lang, m)
			}
		}
	}
}

func TestRedesignSidebarToggleButtonAndShortcut(t *testing.T) {
	state, driver := testDriver(t)
	if !state.panes.Sidebar {
		t.Fatal("sidebar should start open")
	}

	// Single click on sidebar top-right button collapses sidebar immediately
	clickID(t, driver, sidebarToggleID)
	if state.panes.Sidebar {
		t.Fatal("clicking sidebar toggle button did not close sidebar")
	}

	// Single click on main topbar button reopens sidebar immediately
	clickID(t, driver, sidebarToggleID)
	if !state.panes.Sidebar {
		t.Fatal("clicking topbar sidebar toggle button did not reopen sidebar")
	}

	// Collapsing from workspace-search view also closes cleanly on single click
	clickID(t, driver, workspaceOpenID)
	clickID(t, driver, sidebarToggleID)
	if state.panes.Sidebar {
		t.Fatal("clicking sidebar toggle button in workspace search did not close sidebar")
	}

	// Global keyboard shortcut (Cmd+Shift+B / Ctrl+Shift+B) toggles sidebar cleanly
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'b'); err != nil || !handled || !state.panes.Sidebar {
		t.Fatalf("sidebar shortcut did not reopen sidebar: handled=%v err=%v sidebar=%v", handled, err, state.panes.Sidebar)
	}
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'b'); err != nil || !handled || state.panes.Sidebar {
		t.Fatalf("sidebar shortcut did not close sidebar: handled=%v err=%v sidebar=%v", handled, err, state.panes.Sidebar)
	}
}

func TestRedesignViewOutlineShortcut(t *testing.T) {
	state, driver := testDriver(t)
	initial := state.panes.Outline
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'o'); err != nil || !handled || state.panes.Outline == initial {
		t.Fatalf("outline shortcut did not toggle outline: handled=%v err=%v outline=%v", handled, err, state.panes.Outline)
	}
	if handled, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'o'); err != nil || !handled || state.panes.Outline != initial {
		t.Fatalf("second outline shortcut did not restore outline: handled=%v err=%v outline=%v", handled, err, state.panes.Outline)
	}
}

func TestRedesignNativeMenuBarShortcutsAndLiveSync(t *testing.T) {
	state := newModel()
	state.preferences.Language = "zh-CN"

	findItem := func(menus []app.Menu, title string) (app.MenuBarItem, bool) {
		var walk func([]app.MenuBarItem) (app.MenuBarItem, bool)
		walk = func(items []app.MenuBarItem) (app.MenuBarItem, bool) {
			for _, it := range items {
				if it.Title == title {
					return it, true
				}
				if len(it.Submenu) > 0 {
					if found, ok := walk(it.Submenu); ok {
						return found, true
					}
				}
			}
			return app.MenuBarItem{}, false
		}
		for _, m := range menus {
			if found, ok := walk(m.Items); ok {
				return found, true
			}
		}
		return app.MenuBarItem{}, false
	}

	menus := state.menuCtrl().buildNativeMenus()
	expected := map[string]keybindings.Action{
		"新建文档":       keybindings.FileNew,
		"保存":         keybindings.FileSave,
		"偏好设置…":      keybindings.AppSettings,
		"显示侧边栏":      keybindings.ViewSidebar,
		"显示大纲与反向链接":  keybindings.ViewOutline,
		"命令面板…":      keybindings.PaletteCommands,
		"快速打开文件…":    keybindings.PaletteFiles,
		"文内查找…":      keybindings.SearchDocument,
		"工作区全文搜索…":   keybindings.SearchWorkspace,
		"增大字号":       keybindings.FontIncrease,
		"减小字号":       keybindings.FontDecrease,
		"重置默认字号":     keybindings.FontReset,
		"一级标题 H1":    keybindings.FormatHeading1,
		"代码块":        keybindings.FormatCodeBlock,
		"公式块":        keybindings.FormatMathBlock,
		"快速插入菜单…":    keybindings.SlashOpen,
		"高亮 (==…==)": keybindings.FormatHighlight,
		"插入本地图片…":    keybindings.FormatImage,
		"清除格式":       keybindings.FormatClear,
	}
	for title, action := range expected {
		it, ok := findItem(menus, title)
		if !ok {
			t.Fatalf("native menu missing item %q", title)
		}
		want := state.preferences.Shortcuts.Chords(action)[0]
		if it.Shortcut != want {
			t.Errorf("native menu %q shortcut=%+v want %+v", title, it.Shortcut, want)
		}
	}

	// Verify live shortcut customization updates nativeMenuKey and menu chord
	beforeKey := state.menuCtrl().currentNativeMenuKey()
	customChord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'm'}
	updated, err := state.preferences.Shortcuts.Bind(keybindings.ViewSidebar, customChord)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = updated
	if afterKey := state.menuCtrl().currentNativeMenuKey(); afterKey == beforeKey {
		t.Fatal("customizing shortcut did not invalidate nativeMenuKey")
	}
	it, ok := findItem(state.menuCtrl().buildNativeMenus(), "显示侧边栏")
	if !ok || it.Shortcut != customChord {
		t.Fatalf("updated native menu sidebar shortcut=%+v want %+v", it.Shortcut, customChord)
	}
}

func TestRedesignBlankLineRightClickInsertAndFormat(t *testing.T) {
	// 1. Empty document right-click on macOS/Windows nativeTextMenu mode opens Insert & Paragraph submenus
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = true
	state.session.Current().Replace("")
	clickID(t, driver, renderedModeID)

	trailing := contextMenuHit(t, driver, renderedTrailingID)
	if err := driver.ClickButton(trailing.X+40, trailing.Y+40, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open {
		t.Fatal("right-clicking empty blank canvas did not open context menu")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextInsert))
	clickID(t, driver, renderedContextInsertItems.At(0)) // Table 3x3
	if got := state.session.Current().Text(); !strings.Contains(got, "| 列 1 |") {
		t.Fatalf("blank-line right-click Insert Table failed: source=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != "" {
		t.Fatalf("single undo after right-click insert failed: source=%q err=%v", state.session.Current().Text(), err)
	}

	// 2. Trailing blank area below existing heading: right-click -> Insert Code Block
	state2, driver2 := testDriver(t)
	state2.renderedContext.nativeTextMenu = true
	state2.session.Current().Replace("# 标题\n")
	clickID(t, driver2, renderedModeID)
	trailing2 := contextMenuHit(t, driver2, renderedTrailingID)
	if err := driver2.ClickButton(trailing2.X+40, trailing2.Y+40, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state2.renderedContext.open {
		t.Fatal("right-clicking trailing blank line after heading did not open context menu")
	}
	clickID(t, driver2, renderedContextItems.At(renderedContextInsert))
	clickID(t, driver2, renderedContextInsertItems.At(1)) // Code Block
	if got := state2.session.Current().Text(); !strings.Contains(got, "```") {
		t.Fatalf("trailing right-click Insert Code Block failed: source=%q", got)
	}

	// 3. Active virtual empty line right-click -> Paragraph format H2
	state3, driver3 := testDriver(t)
	state3.renderedContext.nativeTextMenu = true
	state3.session.Current().Replace("")
	clickID(t, driver3, renderedModeID)
	clickID(t, driver3, richInputID)
	hit := contextMenuHit(t, driver3, richInputID)
	if err := driver3.ClickButton(hit.X+10, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state3.renderedContext.open {
		t.Fatal("right-clicking active empty virtual line did not open context menu")
	}
	clickID(t, driver3, renderedContextItems.At(renderedContextParagraph))
	clickID(t, driver3, renderedContextParagraphItems.At(2)) // H2
	if got := state3.session.Current().Text(); !strings.HasPrefix(got, "## ") {
		t.Fatalf("blank virtual line right-click H2 failed: source=%q", got)
	}
}

func TestRedesignExportTOCAllFormats(t *testing.T) {
	requirePDFFont(t)
	font, err := publication.LoadPDFFont()
	if err != nil {
		t.Fatal(err)
	}
	source := []byte("# 啊大大\n\n## 子章节\n\ndsadad 大 d\n")

	// 1. PDF auto-TOC emits visible clickable TOC + /Outlines bookmarks
	pdfWithTOC, err := exportpdf.RenderMarkdownWithOptions(source, nil, font, exportpdf.Options{IncludeTOC: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdfWithTOC, []byte("/Outlines")) || !bytes.Contains(pdfWithTOC, []byte("/Subtype /Link")) {
		t.Fatal("PDF with IncludeTOC missing /Outlines or clickable TOC /Link annotations")
	}
	pdfInfo := inspectExportedPDF(t, pdfWithTOC)
	allText := strings.Join(pdfInfo.pageTexts[0], " ")
	if !strings.Contains(allText, "目录") || !strings.Contains(allText, "啊大大") || !strings.Contains(allText, "子章节") {
		t.Fatalf("PDF auto-TOC missing expected headings on page 1: %q", allText)
	}
	// Plain document without headings omits TOC even when IncludeTOC is true
	pdfPlain, err := exportpdf.RenderMarkdownWithOptions([]byte("纯正文无标题\n"), nil, font, exportpdf.Options{IncludeTOC: true})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(pdfPlain, []byte("/Subtype /Link")) {
		t.Fatal("heading-less PDF should not emit TOC links")
	}

	// 2. HTML export emits pure-CSS outline sidebar + anchors + inline [TOC]
	htmlData, err := exporthtml.RenderMarkdown([]byte("[TOC]\n\n"+string(source)), nil)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(htmlData)
	for _, want := range []string{
		`<aside class="markstack-outline"`,
		`<nav class="markstack-toc-inline"`,
		`<a class="markstack-anchor" id="ms-h-1"></a><h1>啊大大</h1>`,
		`href="#ms-h-1"`,
		`href="#ms-h-2"`,
		`default-src 'none'`,
	} {
		if !strings.Contains(htmlStr, want) {
			t.Errorf("HTML export missing %q", want)
		}
	}
	if strings.Contains(htmlStr, "<script") {
		t.Fatal("HTML export must remain zero-JS")
	}

	// 3. DOCX export emits heading bookmarks and clickable [TOC] hyperlinks
	docxData, err := exportdocx.RenderMarkdown([]byte("[TOC]\n\n"+string(source)), nil)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(docxData), int64(len(docxData)))
	if err != nil {
		t.Fatal(err)
	}
	var docXML string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			docXML = string(raw)
		}
	}
	for _, want := range []string{`<w:bookmarkStart w:id="1" w:name="_ms_h_1"/>`, `<w:hyperlink w:anchor="_ms_h_1"`, `目录 / Table of Contents`} {
		if !strings.Contains(docXML, want) {
			t.Errorf("DOCX export missing %q", want)
		}
	}

	// 4. Topbar Export menu toggles PDF Auto-TOC preference cleanly
	state, driver := testDriver(t)
	if state.preferences.HidePDFTOC {
		t.Fatal("PDF Auto-TOC should be enabled by default")
	}
	clickID(t, driver, topExportMenuID)
	clickID(t, driver, topExportTOCID)
	if !state.preferences.HidePDFTOC {
		t.Fatal("clicking topExportTOCID did not toggle HidePDFTOC")
	}
}

func TestRedesignExpandedSlashCommands(t *testing.T) {
	cases := []struct {
		query, wantSubstr string
	}{
		{"h2", "## "},
		{"math", "$$"},
		{"callout", "> [!NOTE]"},
		{"flowchart", "flowchart TD"},
		{"toc", "[TOC]"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, richInputID)
			if err := driver.Type("/"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type(tc.query); err != nil {
				t.Fatal(err)
			}
			if len(state.slashMatches()) == 0 {
				t.Fatalf("slash query %q returned 0 matches", tc.query)
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); !strings.Contains(got, tc.wantSubstr) {
				t.Fatalf("slash /%s produced %q, want substring %q", tc.query, got, tc.wantSubstr)
			}
		})
	}
}

func TestRedesignInPaperTOCAndNarrowFloatingPopover(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.session.Current().Replace("# 第一章\n\n导语内容。\n\n## 第二节\n\n细节内容。\n\n## 第三节\n\n总结。\n")
	state.panes.Outline = false
	if err := driver.Resize(1400, 820); err != nil {
		t.Fatal(err)
	}
	// Wide editor viewport (>= 1040px) with >= 2 headings displays the borderless left TOC rail.
	row0, ok0 := findHitBounds(driver, inPaperTOCRows.At(0))
	row2, ok2 := findHitBounds(driver, inPaperTOCRows.At(2))
	if !ok0 || !ok2 || row0.Bounds.Width < 167 || row0.Bounds.Width > 169 {
		t.Fatalf("expected 168px in-paper TOC rail on 1400x820: ok0=%v ok2=%v row0=%+v", ok0, ok2, row0.Bounds)
	}
	if row0.Bounds.X+row0.Bounds.Width >= state.sourceRect.X {
		t.Fatalf("in-paper TOC rail overlaps source editor: railRight=%v sourceX=%v", row0.Bounds.X+row0.Bounds.Width, state.sourceRect.X)
	}
	// Clicking a TOC row jumps caret to that heading.
	clickID(t, driver, inPaperTOCRows.At(2))
	if state.session.Current().Editor.Caret() <= 10 {
		t.Fatalf("clicking in-paper TOC row 2 did not navigate caret: caret=%d", state.session.Current().Editor.Caret())
	}
	// Clicking hide chevron collapses rail; footer [目录] restores it.
	clickID(t, driver, inPaperTOCHideID)
	if !state.chrome.view.InPaperTOCHidden || m3HasHit(driver, inPaperTOCRows.At(0)) {
		t.Fatal("inPaperTOCHideID did not hide in-paper TOC rail")
	}
	clickID(t, driver, statusTOCToggleID)
	if state.chrome.view.InPaperTOCHidden || !m3HasHit(driver, inPaperTOCRows.At(0)) {
		t.Fatal("footer statusTOCToggleID did not restore in-paper TOC rail")
	}

	// Narrow window (< 1040px editor width): rail hides automatically, footer [目录] opens floating TOC card.
	if err := driver.Resize(900, 700); err != nil {
		t.Fatal(err)
	}
	if m3HasHit(driver, inPaperTOCRows.At(0)) {
		t.Fatal("in-paper TOC rail should auto-hide when editorBounds.Width < 1040")
	}
	clickID(t, driver, statusTOCToggleID)
	if !state.chrome.inPaperTOCPopover || !m3HasHit(driver, inPaperTOCPopRows.At(1)) {
		t.Fatal("narrow footer statusTOCToggleID did not open floating TOC popover")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.inPaperTOCPopover || driver.Snapshot().Focused != statusTOCToggleID {
		t.Fatalf("Escape did not dismiss floating TOC popover and return focus: open=%v focus=%v", state.chrome.inPaperTOCPopover, driver.Snapshot().Focused)
	}
	// Clicking a floating TOC row navigates and closes the popover.
	clickID(t, driver, statusTOCToggleID)
	clickID(t, driver, inPaperTOCPopRows.At(0))
	if state.chrome.inPaperTOCPopover || state.session.Current().Editor.Caret() != 0 {
		t.Fatalf("floating TOC row click failed: open=%v caret=%d", state.chrome.inPaperTOCPopover, state.session.Current().Editor.Caret())
	}
	_ = row2
}
