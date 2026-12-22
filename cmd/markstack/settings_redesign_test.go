package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"markstack/internal/aiclient"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestSettingsRedesignSearchBodyFontAndFullCanvasLayout(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsGeneral)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 1. Live search filters and navigates directly to Writing & Export.
	clickID(t, driver, settingsSearchID)
	if err := driver.Type("pdf"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "PDF") {
		t.Fatal("settings search results did not match PDF")
	}
	clickID(t, driver, settingsSearchHits.At(0))
	if state.settings.section != settingsWriting {
		t.Fatalf("search result navigated to %v, want settingsWriting", state.settings.section)
	}

	// 2. BodyFont toggle persists & clears cleanly across sans/serif/mono.
	scrollSettings(t, driver, 400)
	clickID(t, driver, bodyFontSerifID)
	loaded, err := store.Load()
	if err != nil || loaded.BodyFont != "serif" {
		t.Fatalf("saved BodyFont = %q, err=%v", loaded.BodyFont, err)
	}
	clickID(t, driver, bodyFontMonoID)
	loaded, err = store.Load()
	if err != nil || loaded.BodyFont != "mono" {
		t.Fatalf("saved BodyFont = %q, err=%v", loaded.BodyFont, err)
	}
	clickID(t, driver, bodyFontSystemID)
	loaded, err = store.Load()
	if err != nil || loaded.BodyFont != "" {
		t.Fatalf("restored BodyFont = %q, err=%v", loaded.BodyFont, err)
	}

	// 3. Verify zero overlap or spill across all sections at 740x500, 740x520, and 1200x800 in light & dark mode.
	state.preferences.Labs.MCPServer = true
	sections := []gfx.ID{
		settingsGeneralID, settingsWritingID, settingsShortcutsID,
		settingsImageHostID, settingsSyncID, settingsAIID, settingsMCPID, settingsLabsID, settingsAboutID,
	}
	for _, size := range []struct{ w, h int }{{740, 500}, {740, 520}, {1200, 800}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size.w, size.h, dark), func(t *testing.T) {
				state.dark, state.preferences.Dark = dark, dark
				if err := driver.Resize(size.w, size.h); err != nil {
					t.Fatal(err)
				}
				for _, secID := range sections {
					clickID(t, driver, secID)
					for _, problem := range headless.CheckLayout(driver.Snapshot()) {
						if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
							t.Fatalf("section %v dark=%t layout issue: %+v", secID, dark, problem)
						}
					}
				}
			})
		}
	}
}

func TestVisualAuditScreenshots(t *testing.T) {
	shotDir := os.Getenv("MARKSTACK_VISUAL_AUDIT_DIR")
	if shotDir == "" {
		t.Skip("set MARKSTACK_VISUAL_AUDIT_DIR to capture visual audit screenshots")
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
	archPath := filepath.Join(wsRoot, "架构规划.md")
	dailyPath := filepath.Join(wsRoot, "产品设计日志.md")
	if err := os.WriteFile(archPath, []byte("---\ntags: [architecture, release]\n---\n# 架构规划\n\n本地优先写作架构与无损排版引擎[^1]。\n\n[^1]: 参考 Editorial Studio 2.0 规范。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dailyPath, []byte("# 产品设计日志\n\n今天梳理了架构规划与 #design 以及 #typography 标签体系。\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)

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
	syncStore := syncbackup.StoreForPath(filepath.Join(privDir, "sync.json"))
	syncCfg := syncbackup.DefaultConfig()
	syncCfg.Provider = syncbackup.ProviderWebDAV
	syncCfg.WebDAVEndpoint = "https://dav.example.com/markstack"
	syncCfg.WebDAVUsername = "editorial"
	syncCfg.WebDAVPath = "backups/studio.msbackup"
	syncCfg.LastSyncAt = "2026-12-05 08:00"
	syncCfg.LastSyncStatus = "已与 WebDAV 远端完成同步"
	if err := syncStore.Save(syncCfg, syncbackup.Secrets{Passphrase: "studio-passphrase", WebDAVPassword: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := state.sync.enableSyncBackup(syncStore); err != nil {
		t.Fatal(err)
	}

	state.preferences.Language = "zh-CN"
	state.mcpCoord().loadAIConfig()
	state.ai.config.Providers = []aiclient.AIProviderProfile{
		{ID: "p-codex", Name: "Codex", Provider: "codex-cli", Model: "gpt-6.2-sol"},
		{ID: "p-openai", Name: "OpenAI", Provider: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "sk-fixture", Model: "gpt-5.4"},
	}
	state.ai.config = state.ai.config.WithProfile(state.ai.config.Providers[0])
	state.ai.config.ActiveProviderID = "p-codex"
	state.ai.config = state.ai.config.Normalize()
	state.ai.config.MCPServers = []aiclient.MCPServerConfig{
		{ID: "ext-docs", Name: "研发知识库", Transport: "stdio", Command: "npx", Args: []string{"-y", "docs-mcp"}, Enabled: true, TimeoutSeconds: 15},
	}

	driver := hs.Driver()
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, archPath)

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

	// Editor Right Pane: Tags & Backlinks (Unlinked Mentions)
	clickID(t, driver, outlineToggleID)
	clickID(t, driver, tagsTabID)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if len(state.tags.data.tags) >= 3 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(state.tags.data.tags) > 0 {
		clickID(t, driver, tagRows.At(0))
	}
	capture("10-editor-tags-light", false)

	clickID(t, driver, backlinksTabID)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if len(state.panels.backlinks.data.unlinked) >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	capture("11-editor-backlinks-light", false)

	// Open Settings & capture every section
	state.openSettingsSection(settingsGeneral)
	capture("01-general-light", false)
	capture("01-general-dark", true)

	state.openSettingsSection(settingsWriting)
	capture("02-writing-light", false)
	capture("02-writing-dark", true)
	state.settings.scrollTo(state.settings.scrollbar.MaxOffsetY)
	capture("02b-writing-lower-light", false)

	state.openSettingsSection(settingsShortcuts)
	capture("03-shortcuts-light", false)

	state.openSettingsSection(settingsImageHost)
	capture("04-imagehost-light", false)

	state.openSettingsSection(settingsSync)
	capture("05-sync-light", false)
	if state.sync.form != nil {
		state.sync.form.provider = syncbackup.ProviderNone
		capture("05b-sync-overview-light", false)
		state.sync.form.providerOpen = true
		capture("05c-sync-dropdown-light", false)
		state.sync.form.providerOpen = false
		state.sync.form.provider = syncbackup.ProviderWebDAV
	}

	state.openSettingsSection(settingsAI)
	if state.ai.form != nil {
		state.ai.form.models = []aiclient.ModelInfo{
			{ID: "default"},
			{ID: "gpt-6.2-sol", DisplayName: "GPT-6.2-Sol"},
			{ID: "gpt-6.2-astra", DisplayName: "GPT-6.2-Astra"},
			{ID: "custom/gpt-6-astra", DisplayName: "GPT-6 Astra · custom"},
			{ID: "token-longshine/deepseek-v4.1-flash", DisplayName: "DeepSeek V4.1 Flash"},
		}
		state.ai.form.modelFetchStatus = "已探测到 5 个可用模型（含默认项）"
		state.ai.form.lastLatencyMs = 420
	}
	capture("06-ai-light", false)
	capture("06-ai-dark", true)

	state.openSettingsSection(settingsMCP)
	capture("07-mcp-light", false)

	state.openSettingsSection(settingsAbout)
	capture("08-about-light", false)
	capture("08-about-dark", true)

	// Live Sidebar Search
	clickID(t, driver, settingsSearchID)
	if err := driver.Type("主题"); err != nil {
		t.Fatal(err)
	}
	capture("09-search-light", false)
}
