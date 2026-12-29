//go:build litheplugin && cgo

package main

import (
	"fmt"
	"markstack/internal/editorhost/protocol"
)

func (p *panel) t(zh, en string) string {
	if p.chinese {
		return zh
	}
	return en
}

func (p *panel) status() string {
	if p.composing {
		return p.t("正在组字", "Composing")
	}
	if p.pending != nil || p.command != nil || p.saveNext {
		return p.t("正在同步…", "Updating…")
	}
	if p.rejectedInput && !p.blocked {
		return p.t("本次输入超过 64 KiB，已保留之前的文字。请分段输入。", "Input exceeds the 64 KiB limit. Previous text retained. Try smaller paragraphs.")
	}
	switch p.code {
	case "saved":
		return p.t("已保存", "Saved")
	case "opened":
		return p.t("已打开排版页", "Opened in MarkStack")
	case "workspace":
		return p.t("请先打开本地项目。", "Open a local project first.")
	case "markdown":
		return p.t("请先选择项目中的 Markdown 文档。", "Select a Markdown file in the project first.")
	case "closed":
		return p.t("原文已关闭或改名。请重新从源码页打开。", "The source was closed or renamed. Open it again.")
	case "stale":
		return p.t("原文已改变。请保留草稿后重新载入。", "Source changed. Copy your draft before reloading.")
	case "disk":
		return p.t("磁盘文件有变化，请在源码页处理冲突。", "File changed on disk. Resolve in the source tab.")
	case "busy":
		return p.t("源码正在输入，请稍后重试。", "Finish typing in the source tab and retry.")
	case "readonly":
		return p.t("只读文档", "Read-only document")
	case "unsupported":
		return p.t("Lithe 缺少接口或权限。", "Missing Lithe support or permission.")
	case "recovered":
		return p.t("找到了未确认的输入。请先核对原文，或复制草稿。", "Recovered an unconfirmed draft. Check the source or copy the text.")
	case "selection":
		return p.t("请先选中段落中的文字。", "Select text in the paragraph first.")
	case "lineEnding":
		return p.t("文档含独立 CR 换行，请在源码页编辑。", "File contains a standalone CR. Edit it in the source tab.")
	case "limit":
		return p.t("内容超过宿主限制，请在源码页编辑。", "Content exceeds the host limit. Use the source tab.")
	case "unsafe":
		return p.t("这次编辑可能改动其他 Markdown 标记。请调整段落或复制到源码页。", "Unable to preserve markup. Adjust or copy to source.")
	case "failed", "invalid":
		return p.t("请求未确认。请先检查源码。", "Request unconfirmed. Check the source tab.")
	}
	if p.doc.ReadOnly {
		return p.t("只读", "Read only")
	}
	if p.local() {
		return p.t("等待同步", "Pending")
	}
	if p.doc.Dirty {
		return p.t("已修改", "Modified")
	}
	return p.t("与源码同步", "In sync")
}

func (f *frame) draw() {
	p := f.panel
	if p.title == "" {
		f.box(1, column, 1, 12, 16, func() {
			f.label("MarkStack", 21, false)
			f.label(p.t("在源码页选择 Markdown 文件，再打开排版页。", "Select a Markdown file in Lithe, then open it here."), 14, true)
			if f.button(2, p.t("打开排版页", "Open in MarkStack"), true) {
				p.navigate("open", 0)
			}
			if p.code != "" || p.pending != nil {
				f.label(p.status(), 13, true)
			}
		})
		return
	}
	f.box(3, column, 1, 9, 14, func() {
		f.toolbar()
		if p.finding && (p.selected >= 0 || p.adding) {
			f.findBar()
		}
		// Paint status after sampling this frame's native text and IME.
		defer f.statusLine()
		if p.adding {
			f.box(60, column, 0, 7, 0, func() {
				if p.copyOnly {
					f.label(p.t("冲突草稿，请复制后核对源码", "Conflicting draft — copy and compare with source"), 14, false)
				} else {
					f.label(p.t("文末新段落", "New paragraph at end"), 14, false)
				}
				f.field(61)
				f.box(62, row, 0, 6, 0, func() {
					if !p.blocked && f.button(63, p.t("追加段落", "Append paragraph"), true) && !p.composing && p.draft != "" && p.pending == nil {
						p.command = &protocol.Request{Op: "apply", Page: p.doc.Page, Change: &protocol.Change{Action: "append", Text: p.draft}}
					}
					if !p.blocked && f.button(64, p.t("取消追加", "Cancel append"), false) && !p.composing && p.pending == nil {
						p.adding, p.draft = false, ""
					}
				})
			})
		}
		if p.doc.ID == "" {
			return
		}
		f.box(4, scroll, 1, 12, 0, func() {
			if p.preview {
				f.markdown(5, p.doc.Source, p.title)
				if p.doc.Source == "" {
					f.label(p.t("空文档", "Empty document"), 15, true)
				}
				return
			}
			pick := -2
			for i, b := range p.doc.Blocks {
				f.box(100+i, row, 0, 8, 0, func() {
					f.box(10, column, 0, 3, 0, func() {
						if !b.Editable {
							return
						}
						label := fmt.Sprintf(p.t("编辑 %d", "Edit %d"), p.doc.Page*protocol.PageSize+i+1)
						variant := editIcon
						if p.selected == i {
							variant = 0
							label = p.t("完成", "Done")
						}
						if f.control(11, label, variant) {
							if p.selected == i {
								pick = -1
							} else {
								pick = i
							}
						}
						if b.Task {
							task := p.t("勾选", "Check")
							if b.Checked {
								task = p.t("取消勾选", "Uncheck")
							}
							if f.button(12, task, false) {
								p.action(i, "task")
							}
						}
					})
					f.box(20, column, 1, 5, 0, func() {
						if p.selected == i {
							if b.Kind == "paragraph" || b.Kind == "heading" {
								f.formatting(i, b.Kind)
							}
							f.field(21)
							if p.offerClear && !p.blocked && p.pending == nil && !p.composing {
								f.box(71, row, 0, 6, 0, func() {
									message, action := p.t("已保留原内容。要删除该段吗？", "Text preserved. Delete this paragraph?"), p.t("删除段落", "Delete paragraph")
									if p.isCode() {
										message, action = p.t("已保留原内容。要清空代码吗？", "Code preserved. Clear the entire block?"), p.t("清空代码", "Clear code")
									}
									f.label(message, 13, false)
									if f.button(72, action, false) {
										p.clearField()
									}
									if f.button(73, p.t("保留", "Keep"), false) {
										p.offerClear = false
									}
								})
							}
						} else if b.Preview == "" {
							f.label(p.t("开始写作…", "Start writing…"), 16, true)
						} else {
							f.markdown(22, b.Preview, fmt.Sprintf(p.t("段落 %d", "Paragraph %d"), p.doc.Page*protocol.PageSize+i+1))
						}
					})
				})
			}
			// Read the current editor even if Done or another paragraph
			// was clicked before its field was declared in this frame.
			if pick != -2 {
				p.selectBlock(pick)
			}
		})
	})
}

func (f *frame) toolbar() {
	p := f.panel
	f.box(6, row, 0, 5, 0, func() {
		if p.doc.ID != "" {
			if p.preview {
				if f.button(1, p.t("排版编辑", "Edit"), true) {
					p.navigate("read", p.doc.Page)
				}
			} else {
				if f.button(2, p.t("阅读", "Read"), false) {
					p.navigate("preview", p.doc.Page)
				}
				if !p.doc.ReadOnly && f.button(3, p.t("保存", "Save"), true) {
					p.save()
				}
			}
			if f.button(4, p.t("源码", "Source"), false) {
				p.navigate("source", 0)
			}
		}
		if p.blocked && p.local() {
			if f.button(6, p.t("放弃草稿并重载", "Discard draft and reload"), false) && !p.composing {
				if p.pending == nil {
					p.dropping, p.discardDraft = true, p.draft
					p.command = &protocol.Request{Op: "read", Page: p.doc.Page}
				}
			}
		} else if f.button(5, p.t("刷新", "Refresh"), false) {
			if p.preview {
				p.navigate("preview", p.doc.Page)
			} else {
				p.navigate("read", p.doc.Page)
			}
		}
		pages := (p.doc.Total + protocol.PageSize - 1) / protocol.PageSize
		if !p.preview && pages > 1 {
			if p.doc.Page > 0 && f.button(7, "‹", false) {
				p.navigate("read", p.doc.Page-1)
			}
			f.label(fmt.Sprintf("%d / %d", p.doc.Page+1, pages), 13, true)
			if p.doc.Page+1 < pages && f.button(8, "›", false) {
				p.navigate("read", p.doc.Page+1)
			}
		}
	})
	if p.resumable && p.blocked && p.code == "recovered" && f.button(82, p.t("继续编辑草稿", "Resume draft"), false) {
		p.blocked, p.resumable, p.code = false, false, ""
	}
	if p.doc.ID != "" && !p.preview && !p.adding && !p.doc.ReadOnly && p.selected < 0 {
		if f.button(81, p.t("＋ 新段落", "+ New paragraph"), false) {
			p.beginAppend()
		}
	}
}

func (f *frame) statusLine() {
	p := f.panel
	line := p.status()
	if p.finishRefused && p.blocked {
		line = p.t("未完成，草稿已保留。", "Cannot finish. Draft retained. ") + line
	}
	if p.doc.Path != "" {
		line += "   ·   " + p.doc.Path
	}
	f.label(line, 13, !p.blocked && !p.rejectedInput)
}

func (f *frame) formatting(index int, kind string) {
	p := f.panel
	f.box(23, row, 0, 2, 0, func() {
		for i, item := range []struct{ name, action string }{
			{p.t("正文", "Body"), "body"}, {"H1", "h1"}, {"H2", "h2"}, {"H3", "h3"},
			{p.t("引用", "Quote"), "quote"}, {p.t("列表", "List"), "bullet"}, {p.t("任务", "Task"), "todo"},
		} {
			if f.button(41+i, item.name, false) {
				p.action(index, item.action)
			}
		}
	})
	if kind != "paragraph" {
		return
	}
	f.box(24, row, 0, 4, 0, func() {
		for i, entry := range []struct{ label, action string }{
			{p.t("粗体", "Bold"), "**"}, {p.t("斜体", "Italic"), "*"}, {p.t("删除线", "Strike"), "~~"},
			{p.t("高亮", "Highlight"), "=="}, {p.t("代码", "Code"), "`"},
		} {
			if f.button(30+i, entry.label, false) {
				p.action(index, entry.action)
			}
		}
	})
}
