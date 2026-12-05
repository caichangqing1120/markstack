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

- **沉浸式纸面写作**：在空行输入 ` + "`/`" + ` 唤出斜杠块菜单；选中文字即刻浮现行内排版条；支持「系统无衬线 / 出版衬线 / 等宽打字机」三套正文字体与 6 款纸面阅读主题
- **瞬时导航与检索**：按 ` + "`Cmd/Ctrl + Shift + P`" + ` 打开命令面板（输入 ` + "`#`" + ` 秒跳当前文档任意章节，输入 ` + "`>`" + ` 执行命令），支持双向链接 ` + "`[[笔记名]]`" + `、反向链接与未链接提及
- **可审阅的 AI 与端到端加密同步**：AI 与外部 MCP 工具的所有修改均经过**按段 Diff 审阅卡**确认后才落盘；支持 WebDAV / S3 / Git 端到端 AES-256-GCM 增量同步与本地历史快照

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
    [*] --> 纯纸草稿
    纯纸草稿 --> AI按段审阅 : Diff 逐段确认
    AI按段审阅 --> 端到端同步与发布 : PDF / DOCX / HTML / PNG
    端到端同步与发布 --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title 墨栈写作与交付能力分布
    "双引擎无损编辑" : 35
    "可审阅 AI 与 MCP" : 25
    "端到端加密同步" : 20
    "出版级多格式导出" : 20
` + "```" + `
`
	}
	return `# Welcome to MarkStack

> [!TIP]
> **Calm Paper, Lossless Source**: Native GPU rendering (Zero WebView) with sub-frame typing latency on multi-megabyte files and strict BOM & CRLF preservation.

## Quick Tour

- **Calm Paper Writing**: Type ` + "`/`" + ` on an empty line for the block menu, select text for inline formatting, and pair 6 paper themes with Sans, Editorial Serif, or Monospace typography
- **Instant Navigation**: Open the Command Palette (` + "`Cmd/Ctrl + Shift + P`" + `) and type ` + "`#`" + ` to jump to any heading, or link knowledge with ` + "`[[WikiLinks]]`" + `, Backlinks, and Unlinked Mentions
- **Reviewed AI & E2EE Sync**: Every AI or MCP edit lands in a per-hunk Diff review card before touching disk, backed by AES-256-GCM sync across WebDAV, S3, and Git

` + "```go" + `
package main

import "fmt"

func main() {
	fmt.Println("Hello, MarkStack — Calm Paper, Sharp Mind.")
}
` + "```" + `

` + "```mermaid" + `
stateDiagram-v2
    [*] --> Draft
    Draft --> HunkReview : Per-hunk AI Diff
    HunkReview --> ExportAndSync : PDF / DOCX / HTML / E2EE
    ExportAndSync --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title Studio Capabilities
    "Lossless WYSIWYG" : 35
    "Reviewed AI & MCP" : 25
    "E2EE Sync" : 20
    "Publication Exports" : 20
` + "```" + `
`
}
