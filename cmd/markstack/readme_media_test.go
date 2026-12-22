package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"

	"markstack/internal/onboarding"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestGenerateReadmeHeroMedia(t *testing.T) {
	outDir := os.Getenv("MARKSTACK_GENERATE_README_MEDIA")
	if outDir == "" {
		t.Skip("set MARKSTACK_GENERATE_README_MEDIA=<dir> to regenerate README showcase screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(privDir, "ai.json"))
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(privDir, "sync.json"))

	wsParent := workspace.CleanResolvedPath(t.TempDir())
	wsRoot := filepath.Join(wsParent, "墨栈")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	heroDoc := filepath.Join(wsRoot, "中文长文示例.md")
	enDoc := filepath.Join(wsRoot, "long-form-sample.md")
	guideDoc := filepath.Join(wsRoot, "写作清单.md")

	zhSample, err := os.ReadFile(filepath.Join("..", "..", "examples", "中文长文示例.md"))
	if err != nil {
		t.Fatalf("read zh sample: %v", err)
	}
	enSample, err := os.ReadFile(filepath.Join("..", "..", "examples", "long-form-sample.md"))
	if err != nil {
		t.Fatalf("read en sample: %v", err)
	}
	for path, body := range map[string][]byte{
		heroDoc:  zhSample,
		enDoc:    enSample,
		guideDoc: []byte("# 写作清单\n\n- [x] 原文无损保存（UTF-8 BOM / CRLF）\n- [x] CLREQ 标点挤压与 0.12em 中英微字距\n- [x] 一键复制到公众号 / 知乎\n"),
	} {
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.persistence.snapshots.Dir = filepath.Join(privDir, "snapshots")
	state.chrome.nativeMenuActive = true

	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1320, 840); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(session.PreferencesStore{Path: filepath.Join(privDir, "settings.json")}); err != nil {
		t.Fatal(err)
	}
	onboarding.ApplyFirstLaunchDefaults(&state.preferences)
	state.preferences.Language = "zh-CN"
	state.preferences.ReadingTheme = "paper"
	state.preferences.AppearanceMode = "light"

	driver := hs.Driver()
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, heroDoc)
	for len(state.session.Tabs) > 1 {
		if state.session.Tabs[0].Path != heroDoc {
			state.session.RequestClose(0)
		} else {
			state.session.RequestClose(len(state.session.Tabs) - 1)
		}
	}
	state.session.Active = 0
	state.resetDocumentView()
	state.cmdReg().setViewMode(renderedMode)
	state.panes.Outline = false
	_ = driver.Move(8, 8)

	renderAndSave := func(fileName string) {
		t.Helper()
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if err := hs.Rest(); err != nil {
			t.Fatal(err)
		}
		snap := hs.Snapshot()
		for _, txt := range snap.Texts {
			if strings.Contains(txt.Value, "/private/tmp") || strings.Contains(txt.Value, "/var/folders") {
				t.Fatalf("%s leaked temp path in UI text: %q", fileName, txt.Value)
			}
		}
		for _, problem := range headless.CheckLayout(snap) {
			if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
				t.Fatalf("%s layout issue: %+v", fileName, problem)
			}
		}
		if err := hs.Screenshot(filepath.Join(outDir, fileName)); err != nil {
			t.Fatal(err)
		}
	}

	setThemeMode := func(themeKey, mode string, dark bool) {
		state.preferences.ReadingTheme = themeKey
		state.preferences.AppearanceMode = mode
		state.preferences.Dark = dark
		state.dark = dark
	}

	// 1. Paper Light Rendered Mode (Paper-First borderless topbar, centered .md-hidden title, In-Paper TOC, quiet 26px footer)
	setThemeMode("paper", "light", false)
	renderAndSave("preview-editor.png")
	renderAndSave("01-v127-editor-paper-light.png")

	// 2. Warm Light Rendered Mode (Warm rice paper & cinnabar whole-workbench theme)
	setThemeMode("warm", "light", false)
	renderAndSave("02-v127-editor-warm-light.png")

	// 3. Graphite Dark Rendered Mode (Monochrome architectural stone dark whole-workbench theme)
	setThemeMode("graphite", "dark", true)
	renderAndSave("preview-editor-dark.png")
	renderAndSave("03-v127-editor-graphite-dark.png")
	setThemeMode("paper", "light", false)

	// 4. Settings General Workbench (3-way Light/Dark/System mode + 2x4 miniature workbench theme preview cards)
	state.openSettingsSection(settingsGeneral)
	renderAndSave("preview-settings.png")
	renderAndSave("04-v127-settings-general-themes.png")
	state.dismissSettings()

	// Backup and generated passphrase use isolated, disposable configuration.
	state.openSettingsSection(settingsSync)
	renderAndSave("preview-sync.png")
	clickID(t, driver, syncGeneratePassID)
	renderAndSave("preview-passphrase.png")
	clickID(t, driver, syncCancelPassID)
	state.dismissSettings()

	// 5. 540px Command Palette (Category pills, active theme state, UiKbd keycaps & navigation footer)
	state.paletteCtrl().open(false, gfx.ID{})
	state.palette.query = text.NewEditor("")
	state.paletteCtrl().filter()
	renderAndSave("preview-palette.png")
	renderAndSave("05-v127-command-palette-540px.png")
	state.paletteCtrl().finish(-1)

	// 6. Visual Export Card ([PDF] / [DOCX] / [HTML] format tiles & rich-copy style chips)
	clickID(t, driver, topExportMenuID)
	renderAndSave("06-v127-export-card.png")
	_ = driver.Key(gfx.KeyEscape, 0)

	// 7. English Light Rendered Mode
	state.preferences.Language = "en"
	m5OpenFile(t, driver, enDoc)
	for len(state.session.Tabs) > 1 {
		if state.session.Tabs[0].Path != enDoc {
			state.session.RequestClose(0)
		} else {
			state.session.RequestClose(len(state.session.Tabs) - 1)
		}
	}
	state.session.Active = 0
	state.resetDocumentView()
	state.cmdReg().setViewMode(renderedMode)
	state.previewScroll = 0
	_ = driver.Move(700, 18)
	renderAndSave("preview-editor-en.png")
}
