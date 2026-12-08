package main

import (
	"os"
	"path/filepath"

	"markstack/internal/session"
)

// applyFirstLaunchDefaults configures calm, zero-wizard defaults for brand-new users:
// auto-save enabled, CJK-Latin micro-spacing enabled, CLREQ punctuation compression
// ("all" via zero value), Latin spell check enabled, and all Labs features OFF.
func applyFirstLaunchDefaults(p *session.Preferences) {
	if p == nil {
		return
	}
	p.AutoSave = true
	p.HideFormatBar = true
	p.CJKVisualSpacing = true
	p.DisableSpellCheck = false
	p.PunctCompression = ""
	p.Labs = session.LabsFlags{}
}

func defaultUserDocumentsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Documents"), nil
}

// starterWorkspacePaths computes the localized starter workspace root and welcome file path.
func starterWorkspacePaths(docsDir string, zh bool) (wsRoot, welcomePath string) {
	if zh {
		wsRoot = filepath.Join(docsDir, "墨栈")
		welcomePath = filepath.Join(wsRoot, "欢迎使用 MarkStack.md")
		return wsRoot, welcomePath
	}
	wsRoot = filepath.Join(docsDir, "MarkStack")
	welcomePath = filepath.Join(wsRoot, "Welcome to MarkStack.md")
	return wsRoot, welcomePath
}

// initFirstLaunchStarterWorkspace creates (without overwriting) the localized starter
// folder and 3-minute welcome guide, then opens it directly in rendered mode with zero wizard popups.
func initFirstLaunchStarterWorkspace(state *model, docsDir string) (wsRoot, welcomePath string, created bool) {
	if state == nil || docsDir == "" {
		return "", "", false
	}
	zh := state.local("zh", "en") == "zh"
	wsRoot, welcomePath = starterWorkspacePaths(docsDir, zh)
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		return wsRoot, welcomePath, false
	}
	if _, err := os.Stat(welcomePath); os.IsNotExist(err) {
		if writeErr := os.WriteFile(welcomePath, []byte(welcomeGuideMarkdown(zh)), 0o644); writeErr != nil {
			return wsRoot, welcomePath, false
		}
		created = true
	}
	if changed, err := state.session.RequestWorkspace(wsRoot); err == nil && changed {
		state.recordRecentWorkspace(state.session.Root)
	}
	if err := state.session.OpenMany([]string{welcomePath}); err == nil {
		state.recordRecentFiles([]string{welcomePath})
		state.cmdReg().setViewMode(renderedMode)
		state.resetDocumentView()
		state.previewScroll = 0
		state.focusRequest = renderedModeID
		state.invalidator.Invalidate()
	}
	return wsRoot, welcomePath, created
}

func (state *model) openWelcomeGuide() {
	if !state.prepareDocumentNavigation() {
		return
	}
	zh := state.local("zh", "en") == "zh"
	wantTitle := state.local("欢迎使用 MarkStack.md", "Welcome to MarkStack.md")
	body := welcomeGuideMarkdown(zh)
	var cur *session.Document
	for index, tab := range state.session.Tabs {
		if tab.Path == "" && !tab.Dirty() && (tab.Title == "欢迎使用 MarkStack.md" || tab.Title == "Welcome to MarkStack.md") {
			state.session.Active = index
			cur = tab
			break
		}
	}
	if cur == nil {
		// Reuse the initial blank untitled tab if untouched, otherwise open a new tab.
		if active := state.session.Current(); active != nil && active.Path == "" && !active.Dirty() && active.Text() == "" {
			cur = active
		} else {
			state.newDocument()
			cur = state.session.Current()
		}
		if cur == nil {
			return
		}
	}
	cur.ResetCleanContent(wantTitle, body)
	state.cmdReg().setViewMode(renderedMode)
	state.resetDocumentView()
	state.previewScroll = 0
	state.focusRequest = renderedModeID
	state.invalidator.Invalidate()
}

func welcomeGuideMarkdown(zh bool) string {
	if zh {
		return `# 欢迎使用 MarkStack（墨栈）

> [!TIP]
> **打开即写、不丢字、排版即出版**：Go + Viva 原生渲染（零 WebView、零遥测），原文字节、UTF-8 BOM 与 CRLF/LF 100% 无损保留，可直接修改本页或按 ` + "`Cmd/Ctrl + N`" + ` 新建文稿。

## 3 分钟上手指南

1. **原文无损与单画布编辑**：点击任意段落即可原位编辑，通过顶栏胶囊或 ` + "`Cmd/Ctrl + Alt + 1 / 2 / 3`" + ` 在画布、源码、分栏与锁定阅读间切换；输入 ` + "`/`" + ` 呼出斜杠块菜单，标准 ` + "`.md`" + ` 直接渲染 ` + "`<mark>`" + ` 高亮、` + "`<kbd>`" + ` 键帽、` + "`<details>`" + ` 折叠块与 HTML 表格。
2. **中英双语排版**：默认开启 ` + "`0.12em`" + ` 中英混排微字距、导出端 CLREQ 标点挤压与行首行尾禁则，以及离线英文拼写波浪线检查（右键替换为单步可撤销补丁）；均可在 **设置 -> 写作** 中按需调整。
3. **一键发布与多格式导出**：通过菜单或命令面板（` + "`Cmd/Ctrl + Shift + P`" + `）使用 **复制到公众号**（纯内联样式）、**复制到知乎**、**复制富文本（通用）**，或导出 **PDF**（内置标准/紧凑/技术/学术/公文版心 156×225 mm 五套模板）、**DOCX** 与单文件离线 **HTML**。
4. **实验功能（Labs）按需开启**：知识图谱、Ghost Text 续写、本地 MCP HTTP 服务、CSV 原位表格视图与专注计时器默认关闭以保持界面清爽，可在 **设置 -> 实验室** 随时启用。

### 语法高亮代码块

` + "```go" + `
package main

import "fmt"

func main() {
	fmt.Println("Hello, MarkStack — 打开即写，排版即出版。")
}
` + "```" + `

### 原生离线数学公式与 Mermaid 图表

行内公式 $E = mc^2$ 与经典级数公式：

$$
\sum_{i=1}^{n} x_i^2 = \|x\|_2^2
$$

` + "```mermaid" + `
stateDiagram-v2
    [*] --> 单画布起草
    单画布起草 --> 双语排版校对 : CLREQ + 拼写检查
    双语排版校对 --> 一键发布导出 : 公众号 / 知乎 / PDF / DOCX
    一键发布导出 --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title 墨栈核心能力
    "单画布与原文无损" : 35
    "中英双语排版引擎" : 25
    "一键发布与PDF模板" : 25
    "本地工作区与扩展" : 15
` + "```" + `
`
	}
	return `# Welcome to MarkStack

> [!TIP]
> **Open & write, zero data loss, publication-ready typography**: Native Go + Viva rendering (zero WebView, zero telemetry). Exact source bytes, UTF-8 BOM, and CRLF/LF line endings are preserved verbatim. Edit this note freely or press ` + "`Cmd/Ctrl + N`" + ` for a blank draft.

## 3-Minute Quick Tour

1. **Lossless Single-Canvas Editing**: Click any block to edit in place, switch Canvas / Source / Split / Read from the top bar or via ` + "`Cmd/Ctrl + Alt + 1 / 2 / 3`" + `, or type ` + "`/`" + ` for the block menu. Standard ` + "`.md`" + ` files render ` + "`<mark>`" + `, ` + "`<kbd>`" + `, collapsible ` + "`<details>`" + `, and HTML tables inline.
2. **Chinese-First, Bilingual Typography**: Ships with ` + "`0.12em`" + ` CJK-Latin micro-spacing, CLREQ export punctuation compression & kinsoku line-breaking, and offline Latin spell checking (right-click suggestions apply atomic single-undo patches). Adjust anytime in **Settings -> Writing**.
3. **One-Click Publishing & Export**: Open the menu or Command Palette (` + "`Cmd/Ctrl + Shift + P`" + `) to run **Copy for WeChat** (pure inline styles), **Copy for Zhihu**, **Copy Rich Text (Generic)**, or export **PDF** (Standard, Compact, Tech, Academic, and Official 156×225 mm margin presets), **DOCX**, and self-contained offline **HTML**.
4. **Opt-In Labs**: Knowledge Graph, Ghost Text, local MCP HTTP server, CSV Grid, and Focus Timer stay off by default for a calm writing canvas; enable any of them in **Settings -> Labs**.

### Syntax-Highlighted Code

` + "```go" + `
package main

import "fmt"

func main() {
	fmt.Println("Hello, MarkStack — Calm Paper, Sharp Mind.")
}
` + "```" + `

### Offline Math & Mermaid Diagrams

Inline math $E = mc^2$ and block equation:

$$
\sum_{i=1}^{n} x_i^2 = \|x\|_2^2
$$

` + "```mermaid" + `
stateDiagram-v2
    [*] --> CanvasDraft
    CanvasDraft --> BilingualPolish : Typography & Spell Check
    BilingualPolish --> PublishExport : WeChat / Zhihu / PDF / DOCX
    PublishExport --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title MarkStack Core Focus
    "Single-Canvas Lossless Edit" : 35
    "Bilingual Typography" : 25
    "Publish & PDF Presets" : 25
    "Local Workspace & Sync" : 15
` + "```" + `
`
}
