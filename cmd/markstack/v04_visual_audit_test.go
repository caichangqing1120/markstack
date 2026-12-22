package main

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
	"markstack/internal/keybindings"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestV04VisualAuditScreenshots(t *testing.T) {
	shotDir := os.Getenv("MARKSTACK_VISUAL_AUDIT_DIR")
	if shotDir == "" {
		t.Skip("set MARKSTACK_VISUAL_AUDIT_DIR to capture v0.4.0 visual audit screenshots")
	}
	if err := os.MkdirAll(shotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(privDir, "ai.json"))
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(privDir, "sync.json"))

	wsRoot := workspace.CleanResolvedPath(t.TempDir())
	notePath := filepath.Join(wsRoot, "v04-showcase.md")
	initial := "# MarkStack v0.4.0\n\nLocal-first Markdown studio with E2EE sync.\n\n## Architecture\n\nPure Go + Viva rendering.\n"
	if err := os.WriteFile(notePath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.persistence.snapshots.Dir = filepath.Join(privDir, "snapshots")

	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1120, 740); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(session.PreferencesStore{Path: filepath.Join(privDir, "settings.json")}); err != nil {
		t.Fatal(err)
	}
	state.preferences.Language = "zh-CN"
	state.preferences.WritingGoalWords = 500
	state.ai.config = state.ai.config.WithProfile(aiclient.AIProviderProfile{
		ID: "p-codex", Name: "Codex", Provider: "codex-cli", Model: "gpt-6.2-sol",
	})
	state.ai.config.ActiveProviderID = "p-codex"
	state.ai.config = state.ai.config.Normalize()

	driver := hs.Driver()
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, notePath)

	capture := func(name string, dark bool) {
		t.Helper()
		state.dark = dark
		state.preferences.Dark = dark
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if err := hs.Rest(); err != nil {
			t.Fatal(err)
		}
		for _, problem := range headless.CheckLayout(hs.Snapshot()) {
			if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
				t.Fatalf("%s layout issue: %+v", name, problem)
			}
		}
		if err := hs.Screenshot(filepath.Join(shotDir, name+".png")); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Local History Diff Modal (Light + Dark)
	if state.persistence.snapshots.Dir == "" {
		state.persistence.snapshots.Dir = filepath.Join(t.TempDir(), "snapshots")
	}
	cur := state.session.Current()
	state.persistence.recordLocalSnapshotWithReason(cur, session.SnapshotReasonManual)
	time.Sleep(5 * time.Millisecond)
	cur.Editor.Insert("\n### Export Highlight\n\n```go\nfunc Hello() {}\n```\n")
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	state.persistence.recordLocalSnapshotWithReason(cur, session.SnapshotReasonAutoSave)
	state.openLocalHistory()
	if len(state.panels.localHistory.entries) >= 2 {
		state.panels.localHistory.selected = 1
		state.syncLocalHistoryPreview()
	}
	capture("12-v04-history-diff-light", false)
	capture("12-v04-history-diff-dark", true)
	state.panels.localHistory.open = false

	// 2. Writing Goal inside Stats Popover
	clickID(t, driver, statusStatsID)
	capture("13-v04-stats-goal-light", false)
	state.chrome.statsOpen = false

	// 3. Media Manager with Real PNG Thumbnails, Live Split Preview & Select All
	assetsDir := filepath.Join(wsRoot, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "unused-hero.png"), makeTestPNGBytes(t, 320, 200, color.RGBA{R: 47, G: 107, B: 235, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "cover.png"), makeTestPNGBytes(t, 240, 160, color.RGBA{R: 21, G: 128, B: 61, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "old-diagram.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	state.media.manager.open = true
	state.media.manager.orphans = true
	state.media.manager.root = wsRoot
	state.media.manager.result = markdownmedia.AuditResult{
		TotalBytes: 245760,
		Referenced: []markdownmedia.AuditedImage{{Relative: "assets/cover.png", Bytes: 120000, Documents: []string{"v04-showcase.md"}}},
		Orphans: []markdownmedia.AuditedImage{
			{Relative: "assets/unused-hero.png", Bytes: 81920},
			{Relative: "assets/old-diagram.svg", Bytes: 43840},
		},
	}
	state.media.manager.selected = map[string]bool{"assets/unused-hero.png": true}
	capture("14-v04-media-orphans-light", false)
	state.media.closeMediaManager()

	// 4. AI Chat Panel with Highlighted Code Card, Reasoning Drawer, Retry & Selection Toggle
	clickID(t, driver, outlineToggleID)
	state.aiCtrl().selectRightPane("ai")
	state.aiChat.includeSelection = true
	state.aiChat.messages = []aiChatMessage{
		{role: "user", text: "给我一个 Go HTTP 健康检查示例"},
		{
			role:              "assistant",
			providerLabel:     "Codex · gpt-6.2-sol",
			reasoning:         "Use standard library net/http without external dependencies and return 200 OK.",
			reasoningExpanded: true,
			text:              "可用下面简洁实现：\n\n```go\nhttp.HandleFunc(\"/healthz\", func(w http.ResponseWriter, _ *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n})\n```\n",
		},
	}
	capture("15-v04-aichat-code-light", false)
	capture("15-v04-aichat-code-dark", true)
	state.panes.Outline = false

	// 5. Command Palette # Heading Navigation
	state.paletteCtrl().open(true, gfx.ID{})
	state.palette.query = text.NewEditor("#")
	state.paletteCtrl().filter()
	capture("16-v04-command-headings-light", false)
	state.paletteCtrl().finish(-1)

	// 6. Shortcut Recording State + Prominent Top Banner (Light & Dark + Error)
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, shortcutBindingButtons.At(int(keybindings.PaletteFiles)))
	capture("17-v04-shortcuts-capture-light", false)
	capture("17-v04-shortcuts-capture-dark", true)
	state.onSettingsShortcut(gfx.KeyEvent{Modifiers: keymap.Primary, Text: "c"})
	capture("18-v04-shortcuts-error-light", false)
	state.settings.capturing = keybindings.None
	state.settings.feedback = ""

	// 7. Updated Sync Scope Labels & Subtitles
	state.openSettingsSection(settingsSync)
	capture("19-v04-sync-scope-light", false)
}
