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
	if !p.saveNext && p.pending != nil && p.pending.Op == "save" && !p.matchesDraft(p.pending.Change) {
		return p.t("正在保存 · 新输入尚未保存", "Saving · New edits unsaved")
	}
	if p.saveNext || p.pending != nil && p.pending.Op == "save" {
		return p.t("正在保存…", "Saving…")
	}
	if p.pending != nil || p.command != nil {
		if p.custom && p.pending != nil && p.pending.Op == "apply" {
			return p.t("正在同步 · 未保存", "Updating · Unsaved")
		}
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
		return p.t("原文已关闭或改名。请从项目树重新打开文件。", "The source was closed or renamed. Open it again.")
	case "stale":
		return p.t("原文已改变。请保留草稿后重新载入。", "Source changed. Copy your draft before reloading.")
	case "disk":
		return p.t("磁盘文件有变化。草稿已保留，请先核对文件。", "File changed on disk. Review changes before reloading.")
	case "busy":
		return p.t("文档正在编辑，请稍后重试。", "Document busy. Try again.")
	case "readonly":
		return p.t("只读文档", "Read-only document")
	case "unsupported":
		return p.t("Lithe 缺少接口或权限。", "Missing Lithe support or permission.")
	case "recovered":
		return p.t("找到了未确认的输入。请先核对原文，或复制草稿。", "Recovered an unconfirmed draft. Check the source or copy the text.")
	case "selection":
		return p.t("请先选中段落中的文字。", "Select text in the paragraph first.")
	case "lineEnding":
		return p.t("文档含独立 CR 换行，已暂停编辑。", "File contains a standalone CR. Editing paused.")
	case "limit":
		return p.t("内容超过宿主限制，请缩短本次输入。", "Content exceeds the host limit. Try a shorter edit.")
	case "unsafe":
		return p.t("这次编辑可能改动其他 Markdown 标记。请缩小选区后重试。", "Unable to preserve markup. Try a smaller selection.")
	case "failed", "invalid":
		return p.t("请求未确认。请保留草稿后重试。", "Request unconfirmed. Keep your draft and retry.")
	}
	if p.doc.ReadOnly {
		return p.t("只读", "Read only")
	}
	if p.local() {
		return p.t("等待同步", "Pending")
	}
	if p.doc.Dirty {
		if p.custom {
			return p.t("已修改 · 未保存", "Modified · Unsaved")
		}
		return p.t("已修改", "Modified")
	}
	return p.t("已同步", "In sync")
}

func (f *frame) draw() {
	p := f.panel
	if p.title == "" {
		if p.autoOpen {
			p.autoOpen = false
			p.navigate("open", 0)
		}
		f.box(1, column, 1, 12, 16, func() {
			f.label("MarkStack", 21, false)
			f.label(p.t("选择 Markdown 文件，即可开始写作。", "Select a Markdown file in Lithe, then open it here."), 14, true)
			if f.button(2, p.t("打开排版页", "Open in MarkStack"), true) {
				p.navigate("open", 0)
			}
			if p.code != "" || p.pending != nil {
				f.label(p.status(), 13, true)
			}
		})
		return
	}
	f.box(3, column, 1, 7, 8, func() {
		f.toolbar()
		if p.finding {
			f.findBar()
		}
		// Paint status after sampling this frame's native text and IME.
		defer f.statusLine()
		if p.adding {
			f.box(60, column, 0, 7, 0, func() {
				if p.copyOnly {
					f.label(p.t("草稿已保留，请复制后核对文件", "Conflicting draft — copy and compare with source"), 14, false)
				} else {
					title := p.t("文末新段落", "New paragraph at end")
					switch p.insert.Action {
					case "before":
						title = p.t("在此段前插入", "Insert before")
					case "after":
						title = p.t("在此段后插入", "Insert after")
					case "range":
						title = p.t("跨段编辑 · Markdown", "Edit multiple blocks · Markdown")
					}
					f.label(title, 14, false)
				}
				f.field(61)
				f.box(62, row, 0, 6, 0, func() {
					label := p.t("追加段落", "Append paragraph")
					if p.insert.Action != "append" {
						label = p.t("应用", "Apply")
					}
					if !p.blocked && f.button(63, label, true) && !p.composing && p.draft != "" && p.pending == nil {
						p.command = &protocol.Request{Op: "apply", Page: p.doc.Page, Change: p.insertChange()}
					}
					if p.insert.Action == "range" && p.insert.End+1 < len(p.doc.Blocks) && !p.blocked && f.button(65, p.t("再选一段", "Extend range"), false) {
						p.extendRange()
					}
					if !p.blocked && f.button(64, p.t("取消", "Cancel"), false) && !p.composing && p.pending == nil {
						p.adding, p.draft = false, ""
					}
				})
			})
		}
		if p.doc.ID == "" {
			return
		}
		p.frameID++
		f.pick = -2
		f.document()
		if f.afterInput != nil {
			f.afterInput()
			f.repaint = true
		}
		if d := p.drag; d != nil && d.release {
			p.drag = nil
			if p.beginSelection(d.from, d.anchor, d.to, d.head) {
				f.pick = -2
				f.repaint = true
			}
		}
		if f.done {
			f.pick = -1
		}
		if f.pick != -2 {
			p.selectBlock(f.pick)
			if f.pick >= 0 && p.selected == f.pick && p.rows[f.pick] != nil {
				p.focus = false
				p.fieldSeed = p.draft
			}
			f.repaint = true
		}
	})
}

func (f *frame) block(i int) {
	p := f.panel
	if p.hiddenByDraft(i) {
		return
	}
	b := p.doc.Blocks[i]
	// Plain paragraphs and headings have no gutter or child column.
	// Keep one stable document key across focus changes and undo.
	if (b.Kind == "paragraph" || b.Kind == "heading") && b.Editable && !p.adding && !b.Image && len(b.Cells) == 0 && !b.Task {
		f.box(100+i, column, 0, 3, 0, func() {
			f.writingRow(i)
			if p.selected == i {
				f.clearPrompt()
			}
		})
		return
	}
	gap := float32(6)
	marker := editingMarker(b)
	if b.Kind == "quote" {
		marker = "▏"
	}
	if marker != "" {
		gap = 0
	}
	f.box(100+i, row, 0, gap, 0, func() {
		if b.Task && b.Editable {
			task := p.t("勾选", "Check")
			if b.Checked {
				task = p.t("取消勾选", "Uncheck")
			}
			if f.button(12, task, false) {
				p.action(i, "task")
			}
		}
		if marker != "" {
			f.box(13, column, 0, 0, 5, func() { f.label(marker, 16, true) })
		}
		f.box(20, column, 1, 3, 0, func() {
			label := fmt.Sprintf(p.t("段落 %d", "Paragraph %d"), i+1)
			if p.pictureSpace(i, b) > 0 {
				f.pictures(b.Preview, b.ImageTargets...)
			}
			if len(b.Cells) > 0 && f.table(i) {
				return
			}
			if b.Editable && !p.adding && len(b.Cells) == 0 {
				f.writingRow(i)
				if p.selected == i {
					f.clearPrompt()
				}
				return
			}
			if p.selected == i {
				if len(b.Cells) > 0 {
					f.markdown(22, b.Preview, label)
				}
				f.field(21)
				f.clearPrompt()
				return
			}
			f.box(23, stack, 0, 0, 0, func() {
				if b.Preview == "" {
					f.label(p.t("开始写作…", "Start writing…"), 16, true)
				} else {
					f.markdown(22, b.Preview, label)
				}
				if b.Editable && !p.adding && p.selected != i && f.control(11, fmt.Sprintf(p.t("编辑 %d", "Edit %d"), i+1), editSurface) {
					f.pick = i
				}
			})
		})
	})
}

func (f *frame) statusLine() {
	p := f.panel
	line := p.status()
	if p.finishRefused && p.blocked {
		line = p.t("未完成，草稿已保留。", "Cannot finish. Draft retained. ") + line
	}
	if p.blocked && p.doc.Path != "" {
		line += "   ·   " + p.doc.Path
	}
	f.label(line, 12, !p.blocked && !p.rejectedInput)
}

func (f *frame) formatting(i int, b protocol.Block) {
	p := f.panel
	if p.confirmDelete {
		f.label(p.t("删除当前段落？", "Delete this block?"), 14, false)
		if f.button(91, p.t("确认删除", "Confirm delete"), true) {
			p.action(i, "delete")
			p.confirmDelete = false
		}
		if f.button(92, p.t("取消", "Cancel"), false) {
			p.confirmDelete = false
		}
		return
	}
	if len(b.Cells) > 0 {
		cell := b.Cells[p.cell]
		f.label(fmt.Sprintf(p.t("第 %d 行 · 第 %d 列", "Row %d · Column %d"), cell.Row+1, cell.Column+1), 14, false)
		if p.cell > 0 && f.button(61, p.t("上一格", "Previous cell"), false) {
			f.afterInput = func() { p.chooseCell(p.cell - 1) }
		}
		if p.cell+1 < len(b.Cells) && f.button(62, p.t("下一格", "Next cell"), false) {
			f.afterInput = func() { p.chooseCell(p.cell + 1) }
		}
		return
	}
	if p.linking {
		f.linkBar()
		return
	}
	if p.start != p.end && !p.isCode() && !b.Image {
		for j, item := range []struct{ label, action, style string }{
			{p.t("粗体", "Bold"), "**", "strong"}, {p.t("斜体", "Italic"), "*", "emphasis"}, {p.t("删除线", "Strike"), "~~", "strike"},
			{p.t("高亮", "Highlight"), "==", "highlight"}, {p.t("代码", "Code"), "`", "code"}, {p.t("链接", "Link"), "link", "link"},
		} {
			if f.button(30+j, item.label, p.styled(item.style)) {
				if item.action == "link" {
					p.linking, p.focusLink = true, true
				} else {
					p.action(i, item.action)
				}
			}
		}
		return
	}
	if i+1 < len(p.doc.Blocks) && f.button(55, p.t("跨段", "Multi-block"), false) {
		f.afterInput = func() { p.beginInsert("range", i+1) }
		return
	}
	if !p.isCode() && !b.Image {
		if f.button(57, p.t("段落", "Block"), p.more) {
			p.more = !p.more
		}
	}
	if !p.more && !p.isCode() && !b.Image {
		for j, item := range []struct{ label, action string }{
			{p.t("正文", "Body"), "body"}, {"H1", "h1"}, {"H2", "h2"}, {"H3", "h3"}, {p.t("引用", "Quote"), "quote"}, {p.t("列表", "List"), "bullet"}, {p.t("任务", "Task"), "todo"},
		} {
			if f.button(41+j, item.label, false) {
				p.action(i, item.action)
			}
		}
	}
	if !p.more && !p.isCode() && !b.Image {
		return
	}
	if f.button(51, p.t("前插", "Before"), false) {
		f.afterInput = func() { p.beginInsert("before", 0) }
	}
	if f.button(52, p.t("后插", "After"), false) {
		f.afterInput = func() { p.beginInsert("after", 0) }
	}
	if i > 0 && f.button(53, "↑", false) {
		p.action(i, "up")
	}
	if i+1 < len(p.doc.Blocks) {
		if f.button(54, "↓", false) {
			p.action(i, "down")
		}
	}
	if !p.isCode() && f.button(56, p.t("删除", "Delete"), false) {
		p.confirmDelete = true
	}
}

func (f *frame) clearPrompt() {
	p := f.panel
	if p.offerClear && !p.blocked && p.pending == nil && !p.composing {
		f.box(71, row, 0, 6, 0, func() {
			message, action := p.t("已保留原内容。要删除该段吗？", "Text preserved. Delete this paragraph?"), p.t("删除段落", "Delete paragraph")
			if p.span != nil {
				message, action = p.t("已保留原内容。要删除选中的段落吗？", "Text preserved. Delete the selected paragraphs?"), p.t("删除选中段落", "Delete selected paragraphs")
			} else if p.isCode() {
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

}
