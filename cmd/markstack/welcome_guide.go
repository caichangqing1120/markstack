package main

import (
	"markstack/internal/session"
)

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
	state.setViewMode(renderedMode)
	state.resetDocumentView()
	state.previewScroll = 0
	state.focusRequest = renderedModeID
	state.invalidator.Invalidate()
}

func welcomeGuideMarkdown(zh bool) string {
	if zh {
		return `# 欢迎使用 MarkStack

> [!TIP]
> **温润如纸，原文无损**：原生 GPU 渲染（零 WebView），百万字节大文档按键跟手，原文字节、UTF-8 BOM 与 CRLF/LF 100% 无损保留。

## 一分钟上手指南

- **单画布原生写作与 HTML 融合**：输入 ` + "`/`" + ` 唤出斜杠块菜单，左边距悬停 ` + "`⋮⋮`" + ` 手柄可拖拽重排段落；标准 ` + "`.md`" + ` 直接渲染 ` + "`<mark>`" + ` 荧光、` + "`<kbd>`" + ` 键帽、` + "`<details>`" + ` 折叠块、HTML 表格与实时 ` + "`![[笔记#章节]]`" + ` 嵌入卡片，配齐 ` + "`0.12em`" + ` 中英微字距与 6 款纸面主题
- **瞬时导航、图谱与灵感速记**：按 ` + "`Cmd/Ctrl + Shift + P`" + ` 打开命令面板（输入 ` + "`#`" + ` 秒跳章节），支持 5 万篇级 ` + "`[[拼音/笔记名]]`" + ` 双链补全与聚光灯知识图谱；随时按 ` + "`Alt + Shift + Space`" + ` 呼出全局灵感速记窗秒入今日日记
- **逐句可审阅 AI 与端到端加密同步**：支持 ` + "`@笔记#章节`" + ` 挂载精确上下文胶囊，AI 改写支持**逐句段独立采纳 / 驳回**确认后落盘；内置 WebDAV / S3 / Git 端到端 AES-256-GCM 增量同步与多章合订成书导出

### 代码语法高亮（支持导出与富文本复制）

` + "```go" + `
package main

import "fmt"

func main() {
	fmt.Println("Hello, MarkStack — Calm Paper, Sharp Mind.")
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
    单画布起草 --> 逐句段AI审阅 : 独立采纳或驳回
    逐句段AI审阅 --> 加密同步与成书发布 : PDF / DOCX / HTML / PNG
    加密同步与成书发布 --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title 墨栈写作与交付能力分布
    "单画布与HTML无损编辑" : 35
    "精准AI共写与知识库" : 25
    "端到端加密同步" : 20
    "出版级多格式导出" : 20
` + "```" + `
`
	}
	return `# Welcome to MarkStack

> [!TIP]
> **Calm Paper, Lossless Source**: Native GPU rendering (Zero WebView) with sub-frame typing latency on multi-megabyte files and strict BOM & CRLF preservation.

## Quick Tour

- **Unified Single Canvas & HTML**: Type ` + "`/`" + ` for the block menu or drag the left-margin ` + "`⋮⋮`" + ` handle to reorder blocks; render ` + "`<mark>`" + `, ` + "`<kbd>`" + `, collapsible ` + "`<details>`" + `, HTML tables, and live ` + "`![[note#Section]]`" + ` cards directly in ` + "`.md`" + ` across 6 paper themes
- **Zero-Cliff Vault & Quick Capture**: Jump to any heading via ` + "`Cmd/Ctrl + Shift + P`" + ` (` + "`#`" + `), link 50k+ notes with ` + "`[[WikiLinks]]`" + ` & spotlight graphs, or press ` + "`Alt + Shift + Space`" + ` anywhere to capture thoughts into today's Daily Note
- **Surgical AI & E2EE Sync**: Ground prompts with ` + "`@note#Section`" + ` context capsules, stage AI edits clause-by-clause (` + "`✓ Accept`" + ` / ` + "`✕ Reject`" + `), and sync with AES-256-GCM across WebDAV, S3, and Git

` + "```go" + `
package main

import "fmt"

func main() {
	fmt.Println("Hello, MarkStack — Calm Paper, Sharp Mind.")
}
` + "```" + `

` + "```mermaid" + `
stateDiagram-v2
    [*] --> CanvasDraft
    CanvasDraft --> ClauseReview : Per-clause AI Diff
    ClauseReview --> ExportAndSync : PDF / DOCX / HTML / E2EE
    ExportAndSync --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title Studio Capabilities
    "Single-Canvas & HTML" : 35
    "Surgical AI & Vault" : 25
    "E2EE Sync" : 20
    "Publication Exports" : 20
` + "```" + `
`
}
