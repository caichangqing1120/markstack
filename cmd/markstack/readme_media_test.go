package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"

	"markstack/internal/aiclient"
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
	wsRoot := filepath.Join(wsParent, "MarkStack")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	heroDoc := filepath.Join(wsRoot, "架构设计.md")
	guideDoc := filepath.Join(wsRoot, "写作指南.md")
	heroContent := `# 墨栈 MarkStack

本地优先的原生跨平台 Markdown 工作区，基于 Go + Viva 原生 GPU 渲染，零 WebView、极速冷启动。

> **设计哲学**：文档始终以磁盘上的纯文本为准，支持端到端加密多云同步与可审阅的 AI 协作。

## 离线公式与矢量图表

行内公式 $E = mc^2$ 与 $a^2 + b^2 = c^2$，以及原生离线块级积分公式：

$$\int_{0}^{\infty} e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}$$

` + "```mermaid" + `
flowchart LR
    A[Markdown 原文] --> B[原生渲染引擎]
    B --> C[PDF / DOCX / HTML]
    B --> D[AES-256-GCM 同步]
` + "```" + `

## 语法高亮代码块

` + "```go" + `
func HandleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
` + "```" + `
`
	for name, body := range map[string]string{
		"架构设计.md": heroContent,
		"写作指南.md": "# 写作指南\n\n使用 `/` 呼出斜杠命令，或输入 `[[` 插入双向链接。\n",
		"发布清单.md": "# 发布清单\n\n- [x] 原生三端打包\n- [x] 离线 PDF 与 Mermaid 导出\n",
		"研究笔记.md": "# 研究笔记\n\n关联参考 [[架构设计#离线公式与矢量图表]]。\n",
	} {
		if err := os.WriteFile(filepath.Join(wsRoot, name), []byte(body), 0o644); err != nil {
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
	state.preferences.Language = "zh-CN"
	state.preferences.AutoSave = true
	state.preferences.ReadingTheme = "standard"
	state.preferences.HideFormatBar = true
	state.aiConfig = state.aiConfig.WithProfile(aiclient.AIProviderProfile{
		ID: "p-codex", Name: "Codex", Provider: "codex-cli", Model: "gpt-6.2-sol",
	})
	state.aiConfig.ActiveProviderID = "p-codex"
	state.aiConfig = state.aiConfig.Normalize()

	driver := hs.Driver()
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, guideDoc)
	m5OpenFile(t, driver, heroDoc)
	// Close initial blank tab so the tab strip shows real workspace documents.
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
		for _, problem := range headless.CheckLayout(hs.Snapshot()) {
			if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
				t.Fatalf("%s layout issue: %+v", fileName, problem)
			}
		}
		if err := hs.Screenshot(filepath.Join(outDir, fileName)); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Hero Workspace Screenshot (WYSIWYG Rendered Mode + Math + Mermaid + Outline)
	renderAndSave("preview-editor.png")

	// 2. Modern Settings Workbench Screenshot (Writing & Export with 6 Theme Swatches & Live Preview)
	state.openSettingsSection(settingsWriting)
	renderAndSave("preview-settings.png")
	state.dismissSettings()

	// 3. Command Palette v2 Screenshot (# Heading Navigation with Badges & Line Numbers over WYSIWYG)
	state.openPalette(true, gfx.ID{})
	state.palette.query = text.NewEditor("#")
	state.filterPalette()
	renderAndSave("preview-palette.png")
	state.finishPalette(-1)
}
