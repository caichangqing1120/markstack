package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/aiclient"
	"markstack/internal/keybindings"
	"markstack/internal/session"
)

func findRegistryNativeItem(menus []app.Menu, title string) (app.MenuBarItem, bool) {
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

func TestCommandRegistryUniqueIDsLabelsAndValidActions(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	reg := commandRegistry{state: state}
	specs := reg.allSpecs()
	if len(specs) == 0 {
		t.Fatal("commandRegistry catalog is empty")
	}

	validActions := make(map[keybindings.Action]bool)
	for _, act := range keybindings.Actions() {
		validActions[act] = true
	}

	seen := make(map[commandID]bool, len(specs))
	for _, spec := range specs {
		if spec.id == "" {
			t.Fatalf("empty commandID in spec: %+v", spec)
		}
		if seen[spec.id] {
			t.Fatalf("duplicate commandID %q", spec.id)
		}
		seen[spec.id] = true

		got, ok := reg.spec(spec.id)
		if !ok || got.id != spec.id {
			t.Fatalf("spec lookup failed for %q", spec.id)
		}
		if strings.TrimSpace(spec.zh) == "" || strings.TrimSpace(spec.en) == "" {
			t.Fatalf("command %q has empty bilingual label: zh=%q en=%q", spec.id, spec.zh, spec.en)
		}
		pzh, pen := spec.paletteLabels()
		if strings.TrimSpace(pzh) == "" || strings.TrimSpace(pen) == "" {
			t.Fatalf("command %q has empty palette label: zh=%q en=%q", spec.id, pzh, pen)
		}
		if spec.run == nil {
			t.Fatalf("command %q has nil run handler", spec.id)
		}
		if spec.action != keybindings.None {
			if !validActions[spec.action] {
				t.Fatalf("command %q references invalid keybindings.Action %d", spec.id, spec.action)
			}
			actID := spec.action.ID()
			if actID == "" {
				t.Fatalf("command %q action %d has empty ID", spec.id, spec.action)
			}
			parsed, ok := keybindings.ParseAction(actID)
			if !ok || parsed != spec.action {
				t.Fatalf("command %q action %q failed ParseAction round-trip: got (%v, %v)", spec.id, actID, parsed, ok)
			}
		}
	}

	if _, ok := reg.spec("does.not.exist"); ok {
		t.Fatal("unexpected lookup hit for nonexistent commandID")
	}
}

func TestCommandRegistryLabsGatingConsistency(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "zh-CN"
	state.ai.config.Provider = "openai"
	state.ai.config.APIKey = "test-key"
	state.ai.config.Model = "mock"
	state.ai.config.MCPServers = []aiclient.MCPServerConfig{{Name: "ext", Enabled: true}}

	reg := commandRegistry{state: state}
	menuCtrl := menuBarController{state: state}
	palCtrl := paletteController{state: state}

	gatedIDs := []struct {
		id  commandID
		lab labGate
	}{
		{cmdIDViewVaultGraph, labGateGraph},
		{cmdIDAIGraphLinks, labGateGraph},
		{cmdIDViewGhostText, labGateGhostText},
		{cmdIDFileImportCSV, labGateCSVGrid},
		{cmdIDMCPInsertResource, labGateMCPServer},
		{cmdIDFileManuscriptAudit, labGateManuscriptAudit},
	}

	// Default OFF: every lab-gated command must be hidden across registry, native menus, dropdown menus, and palette.
	for _, g := range gatedIDs {
		spec := reg.mustSpec(g.id)
		if spec.lab != g.lab {
			t.Fatalf("command %q lab gate = %v, want %v", g.id, spec.lab, g.lab)
		}
		if reg.visible(g.id) {
			t.Fatalf("command %q unexpectedly visible while Labs are off", g.id)
		}
	}
	if !reg.visible(cmdIDFileNew) {
		t.Fatal("ungated command file.new unexpectedly hidden when Labs.Graph (iota 0) is off")
	}

	menusOff := menuCtrl.buildNativeMenus()
	for _, id := range []commandID{cmdIDViewVaultGraph, cmdIDViewGhostText, cmdIDFileImportCSV} {
		spec := reg.mustSpec(id)
		if _, ok := findRegistryNativeItem(menusOff, spec.zh); ok {
			t.Fatalf("native menu leaked %q while Labs are off", spec.zh)
		}
	}
	for _, item := range menuCtrl.viewMenuOptions() {
		if item.option.ID == viewMenuItems.At(15) || item.option.ID == viewMenuItems.At(16) {
			t.Fatalf("in-window View menu leaked Labs item %v while off", item.option.ID)
		}
	}
	for _, entry := range menuCtrl.buildTopExportMenuEntries() {
		if entry.option.ID == topExportImportCSVID {
			t.Fatal("Export card leaked CSV import while Labs.CSVGrid is off")
		}
	}
	cmdsOff := palCtrl.commands()
	for _, id := range []commandID{cmdIDViewVaultGraph, cmdIDAIGraphLinks, cmdIDFileImportCSV, cmdIDMCPInsertResource, cmdIDFileManuscriptAudit} {
		pzh, pen := reg.mustSpec(id).paletteLabels()
		for _, entry := range cmdsOff {
			if entry.zh == pzh || entry.en == pen {
				t.Fatalf("palette leaked %q (%q) while Labs are off", pzh, pen)
			}
		}
	}

	// Enable all Labs flags: every gated command becomes visible across all corresponding surfaces.
	state.preferences.Labs = session.LabsFlags{
		Graph:           true,
		GhostText:       true,
		CSVGrid:         true,
		MCPServer:       true,
		FocusTimer:      true,
		ManuscriptAudit: true,
	}
	for _, g := range gatedIDs {
		if !reg.visible(g.id) {
			t.Fatalf("command %q stayed hidden with all Labs enabled", g.id)
		}
	}

	menusOn := menuCtrl.buildNativeMenus()
	for _, id := range []commandID{cmdIDViewVaultGraph, cmdIDViewGhostText, cmdIDFileImportCSV} {
		spec := reg.mustSpec(id)
		if _, ok := findRegistryNativeItem(menusOn, spec.zh); !ok {
			t.Fatalf("native menu missing %q when Labs are enabled", spec.zh)
		}
	}
	var sawGraph, sawGhost, sawCSV bool
	for _, item := range menuCtrl.viewMenuOptions() {
		if item.option.ID == viewMenuItems.At(15) {
			sawGraph = true
		}
		if item.option.ID == viewMenuItems.At(16) {
			sawGhost = true
		}
	}
	if !sawGraph || !sawGhost {
		t.Fatalf("in-window View menu missing Labs items: graph=%v ghost=%v", sawGraph, sawGhost)
	}
	for _, entry := range menuCtrl.buildTopExportMenuEntries() {
		if entry.option.ID == topExportImportCSVID {
			sawCSV = true
		}
	}
	if !sawCSV {
		t.Fatal("Export card missing CSV import when Labs.CSVGrid is enabled")
	}
	cmdsOn := palCtrl.commands()
	for _, id := range []commandID{cmdIDViewVaultGraph, cmdIDAIGraphLinks, cmdIDFileImportCSV, cmdIDMCPInsertResource, cmdIDFileManuscriptAudit} {
		pzh, _ := reg.mustSpec(id).paletteLabels()
		found := false
		for _, entry := range cmdsOn {
			if entry.zh == pzh {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("palette missing %q when Labs are enabled", pzh)
		}
	}
}

func TestCommandRegistryLabelAndShortcutParityAcrossSurfaces(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	reg := commandRegistry{state: state}
	menuCtrl := menuBarController{state: state}
	palCtrl := paletteController{state: state}

	// Custom shortcut override must propagate identically across native menu, in-window menus, and palette.
	customSearch := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'w'}
	customSave := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 's'}
	var err error
	state.preferences.Shortcuts, err = state.preferences.Shortcuts.Bind(keybindings.SearchWorkspace, customSearch)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts, err = state.preferences.Shortcuts.Bind(keybindings.FileSave, customSave)
	if err != nil {
		t.Fatal(err)
	}

	for _, lang := range []string{"zh-CN", "en"} {
		state.preferences.Language = lang
		menus := menuCtrl.buildNativeMenus()

		// Canonical bilingual commandSpec values across surfaces (including 8 paired themes).
		for _, check := range []struct {
			id   commandID
			want string
		}{
			{cmdIDThemeAmber, state.local("琥珀", "Amber")},
			{cmdIDFormatImage, state.local("插入本地图片…", "Insert Image…")},
			{cmdIDFileRegisterAssociations, state.local("关联 .md / .csv 打开方式", "Register .md / .csv File Associations")},
		} {
			spec := reg.mustSpec(check.id)
			if got := state.local(spec.zh, spec.en); got != check.want {
				t.Fatalf("lang=%s spec %q label=%q want %q", lang, check.id, got, check.want)
			}
		}

		// Theme menu label parity with native Themes menu across all 8 paired workbench themes.
		themeOpts := menuCtrl.themeMenuOptions()
		amberLabel := state.local("琥珀", "Amber")
		var sawAmber bool
		for _, opt := range themeOpts {
			if opt.option.Label == amberLabel {
				sawAmber = true
				break
			}
		}
		if !sawAmber {
			t.Fatalf("lang=%s themeMenuOptions missing %q", lang, amberLabel)
		}
		if _, ok := findRegistryNativeItem(menus, amberLabel); !ok {
			t.Fatalf("lang=%s native menu missing theme label %q", lang, amberLabel)
		}
		if len(readingThemeSpecs) != 8 {
			t.Fatalf("readingThemeSpecs len = %d, want 8", len(readingThemeSpecs))
		}
		for _, ts := range readingThemeSpecs {
			wantLbl := state.local(ts.zh, ts.en)
			if _, ok := findRegistryNativeItem(menus, wantLbl); !ok {
				t.Fatalf("lang=%s native menu missing theme %q", lang, wantLbl)
			}
		}
		// ViewFormatBar shortcut parity (Primary+Shift+M).
		if spec := reg.mustSpec(cmdIDViewFormatBar); spec.action != keybindings.ViewFormatBar {
			t.Fatalf("cmdIDViewFormatBar action = %v, want ViewFormatBar", spec.action)
		}

		// Inline format menu Insert Image label parity with native Format menu.
		imageLabel := state.local("插入本地图片…", "Insert Image…")
		var sawInlineImage bool
		for _, it := range menuCtrl.inlineFormatMenuItems() {
			if it.option.ID == inlineFormatItems.At(10) {
				sawInlineImage = it.option.Label == imageLabel
			}
		}
		if !sawInlineImage {
			t.Fatalf("lang=%s inline format menu Insert Image label mismatch (want %q)", lang, imageLabel)
		}
		if _, ok := findRegistryNativeItem(menus, imageLabel); !ok {
			t.Fatalf("lang=%s native menu missing %q", lang, imageLabel)
		}

		// Shortcut parity for SearchWorkspace and FileSave across all 3 surfaces.
		wantSearchLabel := state.preferences.Shortcuts.Label(keybindings.SearchWorkspace)
		wantSaveLabel := state.preferences.Shortcuts.Label(keybindings.FileSave)
		if it, ok := findRegistryNativeItem(menus, state.local("工作区全文搜索…", "Search Workspace…")); !ok || it.Shortcut != customSearch {
			t.Fatalf("lang=%s native Search Workspace shortcut=%+v ok=%v want %+v", lang, it.Shortcut, ok, customSearch)
		}
		if it, ok := findRegistryNativeItem(menus, state.local("保存", "Save")); !ok || it.Shortcut != customSave {
			t.Fatalf("lang=%s native Save shortcut=%+v ok=%v want %+v", lang, it.Shortcut, ok, customSave)
		}
		var viewSearchSC string
		for _, it := range menuCtrl.viewMenuOptions() {
			if it.option.ID == viewMenuItems.At(26) {
				viewSearchSC = it.option.Shortcut
			}
		}
		if viewSearchSC != wantSearchLabel {
			t.Fatalf("lang=%s viewMenuOptions SearchWorkspace shortcut=%q want %q", lang, viewSearchSC, wantSearchLabel)
		}
		var fileSaveSC string
		for _, entry := range menuCtrl.buildFileMenuEntries() {
			if entry.option.ID == saveID {
				fileSaveSC = entry.option.Shortcut
			}
		}
		if fileSaveSC != wantSaveLabel {
			t.Fatalf("lang=%s buildFileMenuEntries Save shortcut=%q want %q", lang, fileSaveSC, wantSaveLabel)
		}
		var palSearchSC, palSaveSC string
		for _, entry := range palCtrl.commands() {
			if entry.en == "Search Across Workspace" {
				palSearchSC = entry.shortcut
			}
			if entry.en == "Save" {
				palSaveSC = entry.shortcut
			}
		}
		if palSearchSC != wantSearchLabel || palSaveSC != wantSaveLabel {
			t.Fatalf("lang=%s palette shortcut mismatch: search=%q (want %q) save=%q (want %q)", lang, palSearchSC, wantSearchLabel, palSaveSC, wantSaveLabel)
		}
	}

	// Highlight vs TableColumnLeft chord suppression when caret is not in an editable table.
	state.preferences.Language = "en"
	if colLeft, ok := findRegistryNativeItem(menuCtrl.buildNativeMenus(), "Insert Column Left"); !ok || !colLeft.Disabled || colLeft.Shortcut != (keymap.Chord{}) {
		t.Fatalf("native Insert Column Left should suppress conflicting highlight chord when disabled: ok=%v item=%+v", ok, colLeft)
	}
}

func TestCommandRegistryBasePaletteAndWorkspaceExportGating(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.preferences.Language = "en"

	palCtrl := paletteController{state: state}
	menuCtrl := menuBarController{state: state}

	// Preserve existing commands alongside the new window, source encoding,
	// backup retry, print, plain copy and paste, and selection color actions.
	base := palCtrl.commands()
	if len(base) != 79 {
		t.Fatalf("base palette count = %d, want 79", len(base))
	}
	styleCommands := map[string]bool{}
	for _, entry := range base {
		if strings.HasPrefix(entry.en, "Shortcut Style: ") {
			styleCommands[entry.en] = true
		}
		if entry.en == "Insert Table (3×3)" || entry.en == "Insert Table" {
			t.Fatalf("this version keeps insert table out of the palette: %+v", entry.en)
		}
	}
	for _, name := range []string{"Shortcut Style: MarkStack Default", "Shortcut Style: Typora", "Shortcut Style: VS Code"} {
		if !styleCommands[name] {
			t.Errorf("palette is missing %q", name)
		}
	}
	if _, ok := findRegistryNativeItem(menuCtrl.buildNativeMenus(), "Copy as Plain Text"); !ok {
		t.Fatal("missing plain copy menu action")
	}

	// Close Workspace omitted from palette & disabled in menus when no root is open.
	if item, ok := findRegistryNativeItem(menuCtrl.buildNativeMenus(), "Close Workspace"); !ok || !item.Disabled {
		t.Fatalf("native Close Workspace with empty root: ok=%v disabled=%v", ok, item.Disabled)
	}
	for _, entry := range menuCtrl.buildFileMenuEntries() {
		if entry.option.ID == menuCloseWorkspaceID && !entry.option.Disabled {
			t.Fatal("File dropdown Close Workspace should be disabled when no root is open")
		}
	}

	// Non-Markdown .txt document keeps Export parent submenu enabled while document exports disable.
	dir := t.TempDir()
	txtPath := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(txtPath, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(txtPath) {
		t.Fatal("openFile(plain.txt) failed")
	}
	menus := menuCtrl.buildNativeMenus()
	if item, ok := findRegistryNativeItem(menus, "Publication Preview and Checks…"); !ok || !item.Disabled {
		t.Fatal("publication preview should be disabled for .txt")
	}
	expParent, ok := findRegistryNativeItem(menus, "Export")
	if !ok || expParent.Disabled {
		t.Fatalf("native Export parent menu should remain enabled for .txt: ok=%v disabled=%v", ok, expParent.Disabled)
	}
	if pdfItem, ok := findRegistryNativeItem(menus, "Export PDF…"); !ok || !pdfItem.Disabled {
		t.Fatalf("native Export PDF… should be disabled for .txt: ok=%v disabled=%v", ok, pdfItem.Disabled)
	}
	if binderItem, ok := findRegistryNativeItem(menus, "Manuscript Binder…"); !ok || binderItem.Disabled {
		t.Fatalf("native Manuscript Binder… should remain enabled for .txt: ok=%v disabled=%v", ok, binderItem.Disabled)
	}
}
