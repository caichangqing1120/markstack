//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/aiclient"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func menuContainsTitle(menus []app.Menu, needle string) bool {
	var walk func(items []app.MenuBarItem) bool
	walk = func(items []app.MenuBarItem) bool {
		for _, item := range items {
			if strings.Contains(item.Title, needle) {
				return true
			}
			if len(item.Submenu) > 0 && walk(item.Submenu) {
				return true
			}
		}
		return false
	}
	for _, menu := range menus {
		if walk(menu.Items) {
			return true
		}
	}
	return false
}

func paletteContainsTitle(commands []paletteEntry, needle string) bool {
	for _, cmd := range commands {
		if strings.Contains(cmd.zh, needle) || strings.Contains(cmd.en, needle) {
			return true
		}
	}
	return false
}

func TestLabsGatingDefaultOffAndOptInOn(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	noteA := filepath.Join(root, "alpha.md")
	noteB := filepath.Join(root, "beta.md")
	csvPath := filepath.Join(root, "data.csv")
	if err := os.WriteFile(noteA, []byte("# Alpha\n\nSee [[beta]].\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# Beta\n\nTarget note.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(csvPath, []byte("name,val\na,1\nb,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	state, hs, driver, _ := openV05HeadlessSession(t, 1120, 760)
	t.Cleanup(state.shutdownBackground)
	m5OpenWorkspace(t, driver, root)
	if _, err := state.session.Open(noteA); err != nil {
		t.Fatal(err)
	}
	state.ai.config.ServerEnabled = true
	state.ai.config.ServerPort = 0
	state.ai.config.MCPServers = []aiclient.MCPServerConfig{{Name: "ext", Enabled: true}}
	state.mcp.runtime.Started = true

	// 1. Default OFF state: all 5 features hidden from menu, palette, settings, and no side effects.
	if state.preferences.Labs != (session.LabsFlags{}) {
		t.Fatalf("expected all Labs default false, got %+v", state.preferences.Labs)
	}
	menusOff := state.menuCtrl().buildNativeMenus()
	for _, title := range []string{"知识图谱", "CSV / TSV", "幽灵续写"} {
		if menuContainsTitle(menusOff, title) {
			t.Fatalf("expected native menu to hide %q when Labs is off", title)
		}
	}
	cmdsOff := state.paletteCtrl().commands()
	for _, title := range []string{"知识图谱", "CSV / TSV", "MCP：", "书稿跨章一致性审计"} {
		if paletteContainsTitle(cmdsOff, title) {
			t.Fatalf("expected command palette to hide %q when Labs is off", title)
		}
	}

	// Graph OFF: openVaultGraphModal and rebuildGlobalGraph are no-ops.
	state.openVaultGraphModal()
	if state.panels.vaultGraph.open || state.panels.vaultGraph.rebuildCount != 0 {
		t.Fatalf("graph unexpectedly opened or rebuilt while disabled: open=%v rebuilds=%d", state.panels.vaultGraph.open, state.panels.vaultGraph.rebuildCount)
	}

	// GhostText OFF: request & Alt+Space trigger are no-ops.
	if state.aiCtrl().requestAIGhostCompletion() {
		t.Fatal("ghost completion unexpectedly started while disabled")
	}
	if res := state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierAlt}); res.Handled {
		t.Fatal("ghost completion shortcut unexpectedly handled while disabled")
	}

	// MCP OFF: applyMCPServer binds no port, settingsMCP redirects to settingsLabs.
	state.mcpCoord().applyServer(0, true)
	if state.mcp.runtime.Server != nil {
		t.Fatal("MCP HTTP server started while Labs.MCPServer is off")
	}
	state.openSettingsSection(settingsMCP)
	if state.settings.section != settingsLabs {
		t.Fatalf("expected settingsMCP redirect to settingsLabs, got %v", state.settings.section)
	}

	assertV05LayoutClean(t, hs, driver, state, "labs-settings-off")
	if m3HasHit(driver, settingsMCPID) {
		t.Fatal("settingsMCPID should be hidden when Labs.MCPServer is off")
	}
	if !m3HasHit(driver, settingsLabsID) || !m3HasHit(driver, labGraphToggleID) || !m3HasHit(driver, labManuscriptAuditToggleID) {
		t.Fatal("expected Labs settings tab and toggles (including ManuscriptAudit) to be rendered")
	}
	state.settingsOpen = false

	// CSV OFF: openCSVFileAsMarkdownTable rejected; opening CSV leaves plain text and no banner button.
	if state.openCSVFileAsMarkdownTable(csvPath) {
		t.Fatal("CSV grid opened while Labs.CSVGrid is off")
	}
	if _, err := state.session.Open(csvPath); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "labs-csv-off")
	if m3HasHit(driver, csvOpenTableViewBtnID) {
		t.Fatal("CSV grid banner button should be hidden when Labs.CSVGrid is off")
	}

	// FocusTimer OFF: stats popover hides timer controls.
	if _, err := state.session.Open(noteA); err != nil {
		t.Fatal(err)
	}
	state.panels.focusTimer.toggle(time.Now())
	state.chrome.statsOpen = true
	assertV05LayoutClean(t, hs, driver, state, "labs-timer-off")
	if m3HasHit(driver, focusTimerToggleID) || state.panels.focusTimer.running {
		t.Fatal("focus timer should be hidden and stopped when Labs.FocusTimer is off")
	}
	state.chrome.statsOpen = false

	// 2. Opt-in ON via preferences: all 6 entries appear and work.
	next := state.preferences
	next.Labs = session.LabsFlags{
		Graph:           true,
		GhostText:       true,
		MCPServer:       true,
		CSVGrid:         true,
		FocusTimer:      true,
		ManuscriptAudit: true,
	}
	state.changeSettings(next)

	menusOn := state.menuCtrl().buildNativeMenus()
	for _, title := range []string{"知识图谱", "CSV / TSV", "幽灵续写"} {
		if !menuContainsTitle(menusOn, title) {
			t.Fatalf("expected native menu to show %q when Labs is on", title)
		}
	}
	cmdsOn := state.paletteCtrl().commands()
	for _, title := range []string{"知识图谱", "CSV / TSV", "MCP：", "书稿跨章一致性审计"} {
		if !paletteContainsTitle(cmdsOn, title) {
			t.Fatalf("expected command palette to show %q when Labs is on", title)
		}
	}

	state.openVaultGraphModal()
	if !state.panels.vaultGraph.open || state.panels.vaultGraph.rebuildCount == 0 {
		t.Fatalf("expected graph modal open when Labs.Graph is on: open=%v rebuilds=%d", state.panels.vaultGraph.open, state.panels.vaultGraph.rebuildCount)
	}
	state.closeVaultGraphModal()

	state.openSettingsSection(settingsMCP)
	if state.settings.section != settingsMCP {
		t.Fatalf("expected settingsMCP section when Labs.MCPServer is on, got %v", state.settings.section)
	}
	assertV05LayoutClean(t, hs, driver, state, "labs-mcp-on")
	if !m3HasHit(driver, settingsMCPID) {
		t.Fatal("expected settingsMCPID visible when Labs.MCPServer is on")
	}
	state.settingsOpen = false

	state.chrome.statsOpen = true
	assertV05LayoutClean(t, hs, driver, state, "labs-timer-on")
	if !m3HasHit(driver, focusTimerToggleID) {
		t.Fatal("expected focus timer button visible when Labs.FocusTimer is on")
	}
	state.chrome.statsOpen = false

	if !state.openCSVFileAsMarkdownTable(csvPath) {
		t.Fatal("expected CSV grid to open when Labs.CSVGrid is on")
	}

	// Turning Labs back off cleans up running states immediately.
	state.panels.focusTimer.toggle(time.Now())
	off := state.preferences
	off.Labs = session.LabsFlags{}
	state.changeSettings(off)
	if state.mcp.runtime.Server != nil || state.panels.focusTimer.running || state.panels.vaultGraph.open || state.panels.manuscriptBinder.auditRunning || state.panels.manuscriptBinder.auditHasReport {
		t.Fatalf("disabling Labs failed to clean up: mcp=%v timer=%v graph=%v auditRun=%v auditReport=%v",
			state.mcp.runtime.Server != nil, state.panels.focusTimer.running, state.panels.vaultGraph.open,
			state.panels.manuscriptBinder.auditRunning, state.panels.manuscriptBinder.auditHasReport)
	}
}

func TestH71LabsManuscriptAuditLifecycleAndUI(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	ch1 := filepath.Join(root, "01-intro.md")
	ch2 := filepath.Join(root, "02-design.md")
	if err := os.WriteFile(ch1, []byte("# 第一章\n\n## 系统架构\n\n介绍 GitHub 协作与 [[missing-note]] 以及 [坏链](nope.md)。\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ch2, []byte("# 第二章\n\n## 系统架构\n\n这里误写成 Github 大小写漂移。\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, hs, driver, _ := openV05HeadlessSession(t, 1120, 760)
	t.Cleanup(state.shutdownBackground)
	m5OpenWorkspace(t, driver, root)

	// 1. Default OFF: no audit button in ManuscriptBinder, no palette entry, startAudit/openWithAudit are no-ops.
	if paletteContainsTitle(state.paletteCtrl().commands(), "书稿跨章一致性审计") {
		t.Fatal("manuscript audit leaked into command palette while Labs.ManuscriptAudit is off")
	}
	state.openManuscriptBinderModal()
	assertV05LayoutClean(t, hs, driver, state, "binder-audit-off")
	if m3HasHit(driver, manuscriptBinderAuditID) {
		t.Fatal("manuscriptBinderAuditID unexpectedly rendered while Labs.ManuscriptAudit is off")
	}
	if state.panels.manuscriptBinder.startAudit(state) || state.panels.manuscriptBinder.auditRunning {
		t.Fatal("manuscript audit started background scan while Labs.ManuscriptAudit is off")
	}
	state.closeManuscriptBinderModal()

	// 2. Enable Labs.ManuscriptAudit: palette command opens binder and runs async panelScan audit.
	next := state.preferences
	next.Labs.ManuscriptAudit = true
	state.changeSettings(next)
	if !paletteContainsTitle(state.paletteCtrl().commands(), "书稿跨章一致性审计") {
		t.Fatal("manuscript audit missing from command palette when Labs.ManuscriptAudit is on")
	}
	state.panels.manuscriptBinder.openWithAudit(state)
	if !state.panels.manuscriptBinder.open {
		t.Fatal("openWithAudit did not open ManuscriptBinder")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !state.panels.manuscriptBinder.auditHasReport && time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		state.panels.manuscriptBinder.drainAudit(state)
		time.Sleep(2 * time.Millisecond)
	}
	if !state.panels.manuscriptBinder.auditHasReport {
		t.Fatalf("manuscript audit panelScan did not complete: running=%v err=%q", state.panels.manuscriptBinder.auditRunning, state.panels.manuscriptBinder.auditErr)
	}
	rep := state.panels.manuscriptBinder.auditReport
	if rep.BrokenLinks < 2 || rep.DuplicateAnchors < 1 || rep.CasingDrifts < 1 {
		t.Fatalf("unexpected manuscript audit report: %+v", rep)
	}
	assertV05LayoutClean(t, hs, driver, state, "binder-audit-on")
	if !m3HasHit(driver, manuscriptBinderAuditID) {
		t.Fatal("expected manuscriptBinderAuditID button when Labs.ManuscriptAudit is on")
	}

	// 3. Disabling Labs.ManuscriptAudit clears report and hides button immediately.
	off := state.preferences
	off.Labs.ManuscriptAudit = false
	state.changeSettings(off)
	assertV05LayoutClean(t, hs, driver, state, "binder-audit-disabled-again")
	if m3HasHit(driver, manuscriptBinderAuditID) || state.panels.manuscriptBinder.auditHasReport || state.panels.manuscriptBinder.auditRunning {
		t.Fatal("disabling Labs.ManuscriptAudit did not hide button and clear audit state")
	}
	state.closeManuscriptBinderModal()
}
