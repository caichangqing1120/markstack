// Package corpus provides the 300-document bilingual golden Markdown corpus
// (50% Chinese, 30% English, 20% bilingual) for byte-level round-trip, parser,
// layout, undo, and export regression testing (plan M26-B).
package corpus

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed testdata/*.md
var embeddedFS embed.FS

// Document is one entry in the golden corpus.
type Document struct {
	Name    string
	Lang    string // "zh", "en", or "bi"
	Heading string // primary heading text expected in exports
	Raw     []byte
}

// Load300 returns 300 deterministic Markdown documents totaling under 2 MiB:
// 150 Chinese (50%), 90 English (30%), and 60 bilingual (20%).
func Load300() []Document {
	zhSeed, _ := embeddedFS.ReadFile("testdata/zh-editorial.md")
	enSeed, _ := embeddedFS.ReadFile("testdata/en-architecture.md")
	biSeed, _ := embeddedFS.ReadFile("testdata/bi-bilingual.md")

	docs := make([]Document, 0, 300)

	// 150 Chinese documents (50%)
	for i := range 150 {
		heading := fmt.Sprintf("中文样本文档 %03d", i+1)
		var b strings.Builder
		if i == 0 {
			docs = append(docs, Document{Name: "zh-001-editorial.md", Lang: "zh", Heading: "原生 Markdown 编辑器的中文排版实践", Raw: append([]byte(nil), zhSeed...)})
			continue
		}
		if i%5 == 0 {
			b.WriteString("\xef\xbb\xbf") // UTF-8 BOM
		}
		if i%3 == 0 {
			fmt.Fprintf(&b, "---\ntitle: %s\ndraft: %t\ntags: [中文, 样本%d]\n---\n\n", heading, i%2 == 0, i%7)
		}
		fmt.Fprintf(&b, "# %s\n\n", heading)
		switch i % 6 {
		case 0:
			// CJK punctuation adjacency & CLREQ stress
			b.WriteString("「这是引文。」（紧邻括号）《中文排版需求》指出：“行首禁则标点不应独立出现。”\n\n")
			b.WriteString("## 细节分析\n\n> [!NOTE]\n> 支持提示框、[[架构设计]] 与脚注[^n1]。\n\n[^n1]: 脚注内容。\n")
		case 1:
			// Technical blog with code & table
			b.WriteString("本文总结高并发服务的延迟排查过程，涵盖火焰图、锁竞争与内存分配。\n\n")
			b.WriteString("| 阶段 | 耗时 | 占比 |\n| :--- | ---: | ---: |\n| 解析 | 1.2ms | 20% |\n| 布局 | 3.4ms | 57% |\n| 绘制 | 1.4ms | 23% |\n\n")
			b.WriteString("```go\nfunc Measure(n int) int { return n * 2 }\n```\n")
		case 2:
			// Academic thesis with inline & display math
			b.WriteString("设样本集合为 $X = \\{x_1, x_2, \\dots, x_n\\}$，其均值满足如下关系：\n\n$$\n\\bar{x} = \\frac{1}{n} \\sum_{i=1}^{n} x_i\n$$\n\n")
			b.WriteString("实验表明算法在万级文档规模下保持线性收敛。\n")
		case 3:
			// Deeply nested lists & tasks
			b.WriteString("- 一级条目甲\n  - 二级条目乙\n    - 三级条目丙\n      - 四级条目丁\n- [x] 已完成任务\n- [ ] 待验证任务\n")
		case 4:
			// Long paragraph line (> 4 KiB)
			b.WriteString(strings.Repeat("长行排版与折行压力测试段落，不丢字不卡顿。", 70))
			b.WriteString("\n\n## 次级标题\n\n恢复常规段落。\n")
		case 5:
			// Mixed inline & block HTML
			b.WriteString("重点内容使用 <mark>荧光标注</mark> 与快捷键 <kbd>Ctrl+S</kbd>。\n\n")
			b.WriteString("<details><summary>折叠详情</summary>\n\n内部说明段落。\n\n</details>\n")
		}
		raw := b.String()
		if i%4 == 0 {
			raw = strings.ReplaceAll(raw, "\n", "\r\n") // Windows CRLF
		}
		docs = append(docs, Document{
			Name:    fmt.Sprintf("zh-%03d.md", i+1),
			Lang:    "zh",
			Heading: heading,
			Raw:     []byte(raw),
		})
	}

	// 90 English documents (30%)
	for i := range 90 {
		if i == 0 {
			docs = append(docs, Document{Name: "en-001-architecture.md", Lang: "en", Heading: "Designing a Local-First Markdown Editor", Raw: append([]byte(nil), enSeed...)})
			continue
		}
		heading := fmt.Sprintf("English Sample %03d", i+1)
		var b strings.Builder
		if i%6 == 0 {
			b.WriteString("\xef\xbb\xbf")
		}
		if i%3 == 0 {
			fmt.Fprintf(&b, "---\ntitle: %s\npublished: %t\n---\n\n", heading, i%2 == 1)
		}
		fmt.Fprintf(&b, "# %s\n\n", heading)
		switch i % 5 {
		case 0:
			b.WriteString("A clean README with [links](https://example.com), **bold**, *italic*, and `inline_code`.\n\n")
			b.WriteString("## Installation\n\n```sh\nbrew install --cask markstack\n```\n")
		case 1:
			// Wide table
			b.WriteString("| Col1 | Col2 | Col3 | Col4 | Col5 | Col6 |\n| --- | --- | --- | --- | --- | --- |\n")
			for r := range 4 {
				fmt.Fprintf(&b, "| v%d-1 | v%d-2 | v%d-3 | v%d-4 | v%d-5 | v%d-6 |\n", r, r, r, r, r, r)
			}
		case 2:
			b.WriteString("Contractions like don't, it's, and hyphenated words like long-form prose.\n\n> Quoted aphorism with footnote[^a].\n\n[^a]: Footnote reference.\n")
		case 3:
			b.WriteString("1. First step\n   1. Sub-step A\n   2. Sub-step B\n2. Second step\n   - Bullet child\n")
		case 4:
			b.WriteString(strings.Repeat("Long English line stress testing wrapping performance without losing bytes. ", 60))
			b.WriteString("\n")
		}
		raw := b.String()
		if i%4 == 1 {
			raw = strings.ReplaceAll(raw, "\n", "\r\n")
		}
		docs = append(docs, Document{
			Name:    fmt.Sprintf("en-%03d.md", i+1),
			Lang:    "en",
			Heading: heading,
			Raw:     []byte(raw),
		})
	}

	// 60 Bilingual documents (20%)
	for i := range 60 {
		if i == 0 {
			docs = append(docs, Document{Name: "bi-001-bilingual.md", Lang: "bi", Heading: "MarkStack 墨栈 — Bilingual Release Guide", Raw: append([]byte(nil), biSeed...)})
			continue
		}
		heading := fmt.Sprintf("双语文档 Bilingual %03d", i+1)
		var b strings.Builder
		if i%5 == 0 {
			b.WriteString("\xef\xbb\xbf")
		}
		fmt.Fprintf(&b, "# %s\n\n", heading)
		b.WriteString("在Go1.26中编写native应用，兼顾Chinese typography与English spellcheck。\n\n")
		b.WriteString("引用 [[note-001|笔记链接]]、![[zh-001#细节分析]] 以及行内公式 $O(n \\log n)$。\n\n")
		if i%2 == 0 {
			b.WriteString("```mermaid\nflowchart LR\n  A[\"输入\"] --> B[\"Export\"]\n```\n")
		} else {
			b.WriteString("<div align=\"center\">Centered 居中内容</div>\n")
		}
		raw := b.String()
		if i%3 == 0 {
			raw = strings.ReplaceAll(raw, "\n", "\r\n")
		}
		docs = append(docs, Document{
			Name:    fmt.Sprintf("bi-%03d.md", i+1),
			Lang:    "bi",
			Heading: heading,
			Raw:     []byte(raw),
		})
	}

	return docs
}

// BuildLargeDocument creates a deterministic ~5 MiB Markdown document for stress checks.
func BuildLargeDocument() []byte {
	chunk := "## 性能章节 Performance Section\n\n墨栈 MarkStack 在处理大体积 Markdown 文件时应保持原生流畅，保留每一字节原文与换行符。\n\n"
	repeats := (5<<20)/len(chunk) + 1
	var b strings.Builder
	b.Grow(repeats*len(chunk) + 64)
	b.WriteString("# Large 5 MiB Stress Document\n\n")
	for range repeats {
		b.WriteString(chunk)
	}
	return []byte(b.String())
}
