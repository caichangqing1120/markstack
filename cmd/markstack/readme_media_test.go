package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"

	"markstack/internal/session"
	"markstack/internal/syncbackup"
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

	wsParent := evalPathClean(t.TempDir())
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
	state.snapshots.Dir = filepath.Join(privDir, "snapshots")
	state.nativeMenuActive = true

	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1240, 820); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(session.PreferencesStore{Path: filepath.Join(privDir, "settings.json")}); err != nil {
		t.Fatal(err)
	}
	applyFirstLaunchDefaults(&state.preferences)
	state.preferences.Language = "zh-CN"
	state.preferences.ReadingTheme = "standard"

	driver := hs.Driver()
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, guideDoc)
	m5OpenFile(t, driver, heroDoc)
	if len(state.session.Tabs) > 2 && state.session.Tabs[0].Path == "" {
		state.session.RequestClose(0)
		state.session.Active = len(state.session.Tabs) - 1
		state.resetDocumentView()
	}
	state.setViewMode(renderedMode)
	state.outline = true
	state.selectRightPane("outline")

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
				if problem.Kind == headless.LayoutOverlap && isCJKPunctCompressionOverlap(problem) {
					continue
				}
				t.Fatalf("%s layout issue: %+v", fileName, problem)
			}
		}
		if err := hs.Screenshot(filepath.Join(outDir, fileName)); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Chinese Light Rendered Mode
	state.dark = false
	state.preferences.Dark = false
	renderAndSave("preview-editor.png")

	// 2. Chinese Dark Rendered Mode
	state.dark = true
	state.preferences.Dark = true
	renderAndSave("preview-editor-dark.png")
	state.dark = false
	state.preferences.Dark = false

	// 3. Settings Workbench (Writing & Typography + Labs tab visible)
	state.openSettingsSection(settingsWriting)
	renderAndSave("preview-settings.png")
	state.dismissSettings()

	// 4. Command Palette (# Heading Navigation over rendered canvas)
	state.openPalette(true, gfx.ID{})
	state.palette.query = text.NewEditor("#")
	state.filterPalette()
	renderAndSave("preview-palette.png")
	state.finishPalette(-1)

	// 5. English Light Rendered Mode
	state.preferences.Language = "en"
	m5OpenFile(t, driver, enDoc)
	state.setViewMode(renderedMode)
	state.previewScroll = 0
	renderAndSave("preview-editor-en.png")
}
