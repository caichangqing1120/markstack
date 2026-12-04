package main

func (state *model) openWelcomeGuide() {
	if !state.prepareDocumentNavigation() {
		return
	}
	state.newDocument()
	cur := state.session.Current()
	if cur == nil {
		return
	}
	cur.Title = state.local("欢迎使用 MarkStack.md", "Welcome to MarkStack.md")
	cur.Replace(welcomeGuideMarkdown(state.local("zh", "en") == "zh"))
	state.setViewMode(renderedMode)
	state.resetDocumentView()
	state.previewScroll = 0
	state.focusRequest = renderedModeID
	state.invalidator.Invalidate()
}

func welcomeGuideMarkdown(zh bool) string {
	if zh {
		return `# 欢迎使用 MarkStack v0.2.0

> [!TIP]
> **原生 GPU 渲染（零 WebView）**：轻量单文件二进制，百万字节大文件按键跟手，原文字节、BOM 与 CRLF/LF 完全无损。

## 核心亮点一览

- **多视图随时切换**：排版模式、分栏模式（双向滚动同步）、源码模式、纯享阅读模式
- **全格式高效导出**：PDF、HTML、**DOCX（内嵌 Mermaid & 公式矢量 SVG + 2x PNG）**、**长图 PNG** 与 **多风格富文本 HTML 复制**
- **AI 写作与图谱增强**：Mermaid 语法自动校验单次重试、大纲章节上下文、词级 Diff 与按段接受审阅卡、反向链接与本地历史快照

### 代码语法高亮（支持导出与富文本复制）

` + "```go" + `
package main

import "fmt"

func main() {
	fmt.Println("Hello, MarkStack v0.2.0!")
}
` + "```" + `

### 数学公式与 Mermaid 图表全家桶

行内公式 $E = mc^2$ 与矩阵块级公式：

$$
\sum_{i=1}^{n} x_i^2 = \|x\|_2^2
$$

` + "```mermaid" + `
stateDiagram-v2
    [*] --> 写作草稿
    写作草稿 --> AI润色审阅 : 按段接受 Diff
    AI润色审阅 --> 一键导出分享 : DOCX / 长图 PNG / 富文本 HTML
    一键导出分享 --> [*]
` + "```" + `

` + "```mermaid" + `
pie showData
    title 核心导出能力矩阵
    "DOCX 矢量图" : 35
    "富文本 HTML 复制" : 30
    "长图 PNG" : 20
    "PDF / 静态 HTML" : 15
` + "```" + `
`
	}
	return `# Welcome to MarkStack v0.2.0

> [!TIP]
> **Native GPU Rendering (Zero WebView)**: fast, lightweight, lossless Markdown with BOM & CRLF preservation.

## Highlights

- **Four Writing Modes**: Rendered WYSIWYG, Split (with bidirectional scroll sync), Source, and Read mode
- **Rich Sharing & Exports**: PDF, HTML, **DOCX (embedded Mermaid & math SVG + 2x PNG)**, **Long PNG cards**, and **themed Copy as Rich Text HTML**
- **AI Assistant & Knowledge Base**: Mermaid validation + auto-retry, outline/section context, word-level per-hunk review cards, backlinks, and local snapshots

` + "```mermaid" + `
pie showData
    title Export Formats
    "DOCX Vector" : 35
    "Rich HTML Copy" : 30
    "Long PNG" : 20
    "PDF / HTML" : 15
` + "```" + `
`
}
