package main

import (
	"strconv"

	"github.com/vivaui/viva/ui"
	"markstack/internal/session"
)

func (view settingsView) paintEditorBehavior(bounds ui.Rect) float32 {
	prefs, local := view.state.preferences, view.state.local
	card := view.groupSized(bounds, local("编辑交互", "Editing Behavior"), 2*view.rowH()+2*view.subRowH())
	y := card.Y
	label := local("表格按内容分配宽度", "Size table columns to content")
	view.toggle(controlTree.ID(page, "table-auto-width"), view.rowAt(card, y, view.subRowH(), false, label, local("关闭后等宽分配，保留已固定的宽度", "Use equal columns when off; keep pinned widths"), 48), label, prefs.TableAutoWidth, func(next *session.Preferences) { next.TableAutoWidth = !next.TableAutoWidth })
	y += view.subRowH()
	tabSize := prefs.CodeTabSize
	if tabSize == 0 {
		tabSize = 4
	}
	view.options(view.rowAt(card, y, view.rowH(), true, local("代码 Tab 宽度", "Code Tab width"), local("保留原有 Tab 与空格缩进风格", "Keep existing tabs and space indentation"), settingsLongControl), strconv.Itoa(tabSize), []settingOption{
		{controlTree.ID(page, "code-tab-2"), "2", "2", ""},
		{controlTree.ID(page, "code-tab-4"), "4", "4", ""},
	}, func(next *session.Preferences, value string) { next.CodeTabSize, _ = strconv.Atoi(value) })
	y += view.rowH()
	label = local("格式符包裹选中内容", "Wrap selected text with formatting")
	view.toggle(controlTree.ID(page, "selection-wrap"), view.rowAt(card, y, view.subRowH(), true, label, local("输入星号、反引号等时保留并包裹选区", "Keep and wrap the selection when typing formatting markers"), 48), label, !prefs.DisableSelectionWrap, func(next *session.Preferences) { next.DisableSelectionWrap = !next.DisableSelectionWrap })
	y += view.subRowH()
	view.options(view.rowAt(card, y, view.rowH(), true, local("新建文件换行", "Line endings for new files"), local("仅用于新文件；已有文件保持原样", "Only new files; keep existing files unchanged"), settingsLongControl), prefs.NewlineForNewFiles(), []settingOption{
		{controlTree.ID(page, "new-file-lf"), "\n", "LF", ""},
		{controlTree.ID(page, "new-file-crlf"), "\r\n", "CRLF", ""},
	}, func(next *session.Preferences, value string) { next.NewFileNewline = value })
	return card.Y + card.Height + view.groupGap()
}
