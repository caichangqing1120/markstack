package keybindings

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

type Action uint8

const (
	None Action = iota
	PaletteFiles
	PaletteCommands
	FileNew
	FileOpen
	FileSave
	FileSaveAs
	AppSettings
	SearchFilename
	SearchDocument
	SearchWorkspace
	TabSelect1
	TabSelect2
	TabSelect3
	TabSelect4
	TabSelect5
	TabSelect6
	TabSelect7
	TabSelect8
	TabSelect9
	TabPrevious
	TabNext
	ViewSource
	ViewSplit
	ViewRead
	ViewRendered
	ViewSidebar
	ViewOutline
	WritingTypewriter
	WritingFocus
	FontIncrease
	FontDecrease
	FontReset
	SourceIndentSelection
	SourceOutdent
	FormatParagraph
	FormatHeading1
	FormatHeading2
	FormatHeading3
	FormatHeading4
	FormatHeading5
	FormatHeading6
	FormatHeadingPromote
	FormatHeadingDemote
	FormatQuote
	FormatBullet
	FormatOrdered
	FormatTask
	FormatTaskToggle
	FormatCodeBlock
	FormatMathBlock
	FormatRule
	FormatBold
	FormatItalic
	FormatUnderline
	FormatInlineCode
	FormatLink
	FormatClear
	FormatStrike
	FormatHighlight
	FormatImage
	ListIndent
	ListOutdent
	TableRowAbove
	TableRowBelow
	TableRowDelete
	TableColumnLeft
	TableColumnRight
	TableColumnDelete
	TableAlignLeft
	TableAlignCenter
	TableAlignRight
	TableDelete
	TableMore
	TableCellNext
	TableCellPrevious
	HTMLTableCellNext
	HTMLTableCellPrevious
	SlashOpen
	CodeLanguage
	CodeExit
	CodeIndent
	CodeOutdent
	AIQuickPrompt
	ViewAIChat
	FileDailyNote
	ViewFormatBar
	PastePlain
	InterfaceReset
	CopyPlain
	actionCount
)

type Context uint8

const (
	ContextGlobal Context = iota
	ContextMarkdown
	ContextRich
	ContextTable
	ContextCode
	ContextHTML
	ContextSource
)

type scope uint8

const (
	scopeGlobal scope = iota
	scopeMarkdown
	scopeRich
	scopeTable
	scopeCode
	scopeList
	scopeHTML
	scopeSource
)

type definition struct {
	id, zh, en, category string
	scope                scope
	defaults             [3]keymap.Chord
}

func char(modifiers gfx.Modifiers, value byte) keymap.Chord {
	return keymap.Chord{Modifiers: modifiers, Char: value}
}

func named(modifiers gfx.Modifiers, value gfx.Key) keymap.Chord {
	return keymap.Chord{Modifiers: modifiers, Key: value}
}

func tableRightAlignModifiers() gfx.Modifiers {
	modifiers := keymap.Primary | gfx.ModifierShift
	if keymap.Primary == gfx.ModifierMeta {
		modifiers |= gfx.ModifierAlt
	}
	return modifiers
}

var definitions = [...]definition{
	PaletteFiles:          {"palette.files", "快速打开文件", "Quick Open File", "palette", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 'p')}},
	PaletteCommands:       {"palette.commands", "命令面板", "Command Palette", "palette", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'p')}},
	FileNew:               {"file.new", "新建文档", "New Document", "file", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 'n')}},
	FileOpen:              {"file.open", "打开文件", "Open File", "file", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 'o')}},
	FileSave:              {"file.save", "保存", "Save", "file", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 's')}},
	FileSaveAs:            {"file.save_as", "另存为", "Save As", "file", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 's')}},
	AppSettings:           {"app.settings", "设置", "Settings", "file", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, ',')}},
	SearchFilename:        {"search.filename", "文件名搜索", "Find File Name", "search", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 'f')}},
	SearchDocument:        {"search.document", "文档内查找", "Find in Document", "search", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'f')}},
	SearchWorkspace:       {"search.workspace", "工作区搜索", "Search Workspace", "search", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'f')}},
	TabSelect1:            {"tab.select_1", "第 1 个标签", "Select Tab 1", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '1')}},
	TabSelect2:            {"tab.select_2", "第 2 个标签", "Select Tab 2", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '2')}},
	TabSelect3:            {"tab.select_3", "第 3 个标签", "Select Tab 3", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '3')}},
	TabSelect4:            {"tab.select_4", "第 4 个标签", "Select Tab 4", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '4')}},
	TabSelect5:            {"tab.select_5", "第 5 个标签", "Select Tab 5", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '5')}},
	TabSelect6:            {"tab.select_6", "第 6 个标签", "Select Tab 6", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '6')}},
	TabSelect7:            {"tab.select_7", "第 7 个标签", "Select Tab 7", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '7')}},
	TabSelect8:            {"tab.select_8", "第 8 个标签", "Select Tab 8", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '8')}},
	TabSelect9:            {"tab.select_9", "第 9 个标签", "Select Tab 9", "navigation", scopeGlobal, [3]keymap.Chord{char(gfx.ModifierAlt, '9')}},
	TabPrevious:           {"tab.previous", "上一个标签", "Previous Tab", "navigation", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, '['), named(gfx.ModifierControl|gfx.ModifierShift, gfx.KeyTab)}},
	TabNext:               {"tab.next", "下一个标签", "Next Tab", "navigation", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, ']'), named(gfx.ModifierControl, gfx.KeyTab)}},
	ViewSource:            {"view.source", "源码模式", "Source Mode", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, '1')}},
	ViewSplit:             {"view.split", "分栏模式", "Split Mode", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, '2')}},
	ViewRead:              {"view.read", "阅读模式", "Read Mode", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, '3')}},
	ViewRendered:          {"view.rendered", "排版模式", "Rendered Mode", "view", scopeGlobal, [3]keymap.Chord{}},
	ViewSidebar:           {"view.sidebar", "切换侧边栏", "Toggle Sidebar", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'b')}},
	ViewOutline:           {"view.outline", "切换大纲与反向链接", "Toggle Outline & Backlinks", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'o')}},
	WritingTypewriter:     {"writing.typewriter", "打字机模式", "Typewriter Mode", "writing", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 't')}},
	WritingFocus:          {"writing.focus", "专注模式", "Focus Mode", "writing", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'd')}},
	FontIncrease:          {"font.increase", "增大字号", "Increase Font Size", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, '='), char(keymap.Primary|gfx.ModifierShift, '='), char(keymap.Primary, '+')}},
	FontDecrease:          {"font.decrease", "减小字号", "Decrease Font Size", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, '-')}},
	FontReset:             {"font.reset", "重置字号", "Reset Font Size", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt|gfx.ModifierShift, '0')}},
	InterfaceReset:        {"interface.reset", "重置界面字号", "Reset Interface Text Size", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, '0')}},
	SourceIndentSelection: {"source.indent_selection", "缩进源码选区", "Indent Source Selection", "source", scopeSource, [3]keymap.Chord{named(0, gfx.KeyTab)}},
	SourceOutdent:         {"source.outdent", "减少源码缩进", "Outdent Source", "source", scopeSource, [3]keymap.Chord{named(gfx.ModifierShift, gfx.KeyTab)}},
	FormatParagraph:       {"format.paragraph", "正文", "Paragraph", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '0')}},
	FormatHeading1:        {"format.heading_1", "一级标题", "Heading 1", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '1')}},
	FormatHeading2:        {"format.heading_2", "二级标题", "Heading 2", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '2')}},
	FormatHeading3:        {"format.heading_3", "三级标题", "Heading 3", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '3')}},
	FormatHeading4:        {"format.heading_4", "四级标题", "Heading 4", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '4')}},
	FormatHeading5:        {"format.heading_5", "五级标题", "Heading 5", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '5')}},
	FormatHeading6:        {"format.heading_6", "六级标题", "Heading 6", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '6')}},
	FormatHeadingPromote:  {"format.heading_promote", "提升标题级别", "Promote Heading", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, ']')}},
	FormatHeadingDemote:   {"format.heading_demote", "降低标题级别", "Demote Heading", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, '[')}},
	FormatQuote:           {"format.quote", "引用", "Block Quote", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'q')}},
	FormatBullet:          {"format.bullet", "无序列表", "Bullet List", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'u')}},
	FormatOrdered:         {"format.ordered", "有序列表", "Ordered List", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'o')}},
	FormatTask:            {"format.task", "任务列表", "Task List", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'x')}},
	FormatTaskToggle:      {"format.task_toggle", "切换任务完成状态", "Toggle Task", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 't')}},
	FormatCodeBlock:       {"format.code_block", "代码块", "Code Block", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'c')}},
	FormatMathBlock:       {"format.math_block", "公式块", "Math Block", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'b')}},
	FormatRule:            {"format.rule", "水平分割线", "Horizontal Rule", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, '-')}},
	FormatBold:            {"format.bold", "加粗", "Bold", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, 'b')}},
	FormatItalic:          {"format.italic", "斜体", "Italic", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, 'i')}},
	FormatUnderline:       {"format.underline", "下划线", "Underline", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, 'u')}},
	FormatInlineCode:      {"format.inline_code", "行内代码", "Inline Code", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '`')}},
	FormatLink:            {"format.link", "插入链接", "Insert Link", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, 'k')}},
	FormatClear:           {"format.clear", "清除格式", "Clear Formatting", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary, '\\')}},
	FormatStrike:          {"format.strike", "删除线", "Strikethrough", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'x')}},
	FormatHighlight:       {"format.highlight", "高亮", "Highlight", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'h')}},
	FormatImage:           {"format.image", "插入图片", "Insert Image", "format", scopeMarkdown, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'i')}},
	ListIndent:            {"format.list_indent", "增加列表缩进", "Indent List", "format", scopeList, [3]keymap.Chord{named(0, gfx.KeyTab)}},
	ListOutdent:           {"format.list_outdent", "减少列表缩进", "Outdent List", "format", scopeList, [3]keymap.Chord{named(gfx.ModifierShift, gfx.KeyTab)}},
	TableRowAbove:         {"table.row_above", "上方插入行", "Insert Row Above", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'u')}},
	TableRowBelow:         {"table.row_below", "下方插入行", "Insert Row Below", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'j')}},
	TableRowDelete:        {"table.row_delete", "删除行", "Delete Row", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'd')}},
	TableColumnLeft:       {"table.column_left", "左侧插入列", "Insert Column Left", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'h')}},
	TableColumnRight:      {"table.column_right", "右侧插入列", "Insert Column Right", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'l')}},
	TableColumnDelete:     {"table.column_delete", "删除列", "Delete Column", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'k')}},
	TableAlignLeft:        {"table.align_left", "左对齐", "Align Left", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, '1')}},
	TableAlignCenter:      {"table.align_center", "居中对齐", "Align Center", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, '2')}},
	TableAlignRight:       {"table.align_right", "右对齐", "Align Right", "table", scopeTable, [3]keymap.Chord{char(tableRightAlignModifiers(), '3')}},
	TableDelete:           {"table.delete", "删除表格", "Delete Table", "table", scopeTable, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, '0')}},
	TableMore:             {"table.more", "更多表格操作", "More Table Actions", "table", scopeTable, [3]keymap.Chord{named(gfx.ModifierAlt, gfx.KeyDown)}},
	TableCellNext:         {"table.cell_next", "下一个 Markdown 表格单元格", "Next Markdown Table Cell", "table", scopeTable, [3]keymap.Chord{named(0, gfx.KeyTab)}},
	TableCellPrevious:     {"table.cell_previous", "上一个 Markdown 表格单元格", "Previous Markdown Table Cell", "table", scopeTable, [3]keymap.Chord{named(gfx.ModifierShift, gfx.KeyTab)}},
	SlashOpen:             {"slash.open", "打开块插入菜单", "Open Insert Menu", "insert", scopeRich, [3]keymap.Chord{char(keymap.Primary, '/')}},
	CodeLanguage:          {"code.language", "切换代码语言", "Change Code Language", "code", scopeCode, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'l')}},
	CodeExit:              {"code.exit", "退出代码块", "Exit Code Block", "code", scopeCode, [3]keymap.Chord{named(keymap.Primary, gfx.KeyEnter)}},
	CodeIndent:            {"code.indent", "缩进代码", "Indent Code", "code", scopeCode, [3]keymap.Chord{named(0, gfx.KeyTab)}},
	CodeOutdent:           {"code.outdent", "减少代码缩进", "Outdent Code", "code", scopeCode, [3]keymap.Chord{named(gfx.ModifierShift, gfx.KeyTab)}},
	HTMLTableCellNext:     {"html_table.cell_next", "下一个 HTML 表格单元格", "Next HTML Table Cell", "table", scopeHTML, [3]keymap.Chord{named(0, gfx.KeyTab)}},
	HTMLTableCellPrevious: {"html_table.cell_previous", "上一个 HTML 表格单元格", "Previous HTML Table Cell", "table", scopeHTML, [3]keymap.Chord{named(gfx.ModifierShift, gfx.KeyTab)}},
	AIQuickPrompt:         {"ai.quick_prompt", "AI 快捷写作", "AI Quick Prompt", "ai", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 'j')}},
	ViewAIChat:            {"view.ai_chat", "切换 AI 助手面板", "Toggle AI Assistant Panel", "ai", scopeGlobal, [3]keymap.Chord{char(keymap.Primary, 'l')}},
	FileDailyNote:         {"file.daily_note", "打开今日日记", "Open Today's Daily Note", "file", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierAlt, 'y')}},
	ViewFormatBar:         {"view.format_bar", "切换格式工具栏", "Toggle Formatting Toolbar", "view", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'm')}},
	PastePlain:            {"format.paste_plain", "粘贴纯文本", "Paste as Plain Text", "format", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'v')}},
	CopyPlain:             {"format.copy_plain", "复制为纯文本", "Copy as Plain Text", "format", scopeGlobal, [3]keymap.Chord{char(keymap.Primary|gfx.ModifierShift, 'c')}},
}

func Actions() []Action {
	actions := make([]Action, 0, actionCount-1)
	for action := Action(1); action < actionCount; action++ {
		actions = append(actions, action)
	}
	return actions
}

func ParseAction(id string) (Action, bool) {
	for action := Action(1); action < actionCount; action++ {
		if definitions[action].id == id {
			return action, true
		}
	}
	return None, false
}

func (action Action) ID() string {
	if action == None || action >= actionCount {
		return ""
	}
	return definitions[action].id
}

func (action Action) Labels() (zh, en, category string) {
	if action == None || action >= actionCount {
		return "", "", ""
	}
	definition := definitions[action]
	return definition.zh, definition.en, definition.category
}
