package main

import (
	"fmt"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/themepack"
)

func commandSpecsFormatting() []commandSpec {
	return []commandSpec{
		// Paragraph & Block Formatting
		formatSpec(cmdIDFormatPromote, "提升标题级别", "Promote Heading", cmdPromote),
		formatSpec(cmdIDFormatDemote, "降低标题级别", "Demote Heading", cmdDemote),
		formatSpec(cmdIDFormatHeadingCenter, "标题居中", "Center Heading", cmdHeadingCenter),
		formatSpec(cmdIDFormatTable, "插入表格 (3×3)", "Insert Table (3×3)", cmdTable),
		formatSpec(cmdIDFormatLegacyTable, "插入表格", "Insert Table", cmdLegacyTable),
		formatSpec(cmdIDFormatQuote, "引用", "Block Quote", cmdQuote),
		formatSpec(cmdIDFormatBullet, "无序列表", "Bullet List", cmdBullet),
		formatSpec(cmdIDFormatOrdered, "有序列表", "Ordered List", cmdOrdered),
		formatSpec(cmdIDFormatTask, "任务列表", "Task List", cmdTask),
		formatSpec(cmdIDFormatToggleTask, "切换任务完成状态", "Toggle Task", cmdToggleTask),
		formatSpec(cmdIDFormatIndent, "增加缩进", "Indent List", cmdIndent),
		formatSpec(cmdIDFormatOutdent, "减少缩进", "Outdent List", cmdOutdent),
		formatSpec(cmdIDFormatAbove, "在上方插入段落", "Insert Paragraph Above", cmdAbove),
		formatSpec(cmdIDFormatBelow, "在下方插入段落", "Insert Paragraph Below", cmdBelow),
		formatSpec(cmdIDFormatCodeBlock, "代码块", "Code Block", cmdCodeBlock),
		formatSpec(cmdIDFormatMathBlock, "公式块", "Math Block", cmdMathBlock),
		formatSpec(cmdIDFormatFlowchart, "Mermaid 流程图", "Mermaid Flowchart", cmdFlowchart),
		formatSpec(cmdIDFormatSequence, "Mermaid 时序图", "Mermaid Sequence Diagram", cmdSequence),
		formatSpec(cmdIDFormatStateDiagram, "状态图 State", "State Diagram", cmdStateDiagram),
		formatSpec(cmdIDFormatClassDiagram, "类图 Class", "Class Diagram", cmdClassDiagram),
		formatSpec(cmdIDFormatERDiagram, "实体关系 ER 图", "ER Diagram", cmdERDiagram),
		formatSpec(cmdIDFormatPieChart, "饼图 Pie", "Pie Chart", cmdPieChart),
		formatSpec(cmdIDFormatRule, "水平分割线", "Horizontal Rule", cmdRule),
		formatSpec(cmdIDFormatTOC, "内容目录 [TOC]", "Table of Contents [TOC]", cmdTOC),
		formatSpec(cmdIDFormatFrontMatter, "YAML Front Matter", "YAML Front Matter", cmdFrontMatter),
		formatSpec(cmdIDFormatFootnote, "插入脚注 [^1]", "Insert Footnote [^1]", cmdFootnote),
		{
			id:      cmdIDFormatSlashOpen,
			zh:      "快速插入菜单…",
			en:      "Quick Insert Menu…",
			action:  keybindings.SlashOpen,
			enabled: func(r commandRegistry) bool { return r.canFormat() && r.state.mode == renderedMode },
			run:     func(r commandRegistry) { r.state.startSlashMenu(true) },
		},
	}
}

func commandSpecsInlineFormatting() []commandSpec {
	return []commandSpec{
		// Inline Formatting
		formatSpec(cmdIDFormatBold, "加粗", "Bold", cmdBold),
		formatSpec(cmdIDFormatItalic, "斜体", "Italic", cmdItalic),
		formatSpec(cmdIDFormatUnderline, "下划线", "Underline", cmdUnderline),
		formatSpec(cmdIDFormatStrike, "删除线", "Strikethrough", cmdStrike),
		formatSpec(cmdIDFormatInlineCode, "行内代码", "Inline Code", cmdInlineCode),
		formatSpec(cmdIDFormatInlineMath, "行内公式 ($…$)", "Inline Math ($…$)", cmdInlineMath),
		formatSpec(cmdIDFormatHighlight, "高亮 (==…==)", "Highlight (==…==)", cmdHighlight),
		{id: cmdIDFormatForegroundColor, zh: "文字颜色", en: "Text color", icon: icons.Type, enabled: commandRegistry.canColorSelection, run: func(r commandRegistry) { openForegroundColor(r.state) }},
		{id: cmdIDFormatBackgroundColor, zh: "背景颜色", en: "Background color", icon: icons.Highlighter, enabled: commandRegistry.canColorSelection, run: func(r commandRegistry) { openBackgroundColor(r.state) }},
		{id: cmdIDFormatClearColors, zh: "清除颜色", en: "Clear colors", icon: icons.Eraser, enabled: commandRegistry.canColorSelection, run: func(r commandRegistry) { clearSelectionColors(r.state) }},
		formatSpec(cmdIDFormatSuperscript, "上标", "Superscript", cmdSuperscript),
		formatSpec(cmdIDFormatSubscript, "下标", "Subscript", cmdSubscript),
		formatSpec(cmdIDFormatLink, "超链接", "Link", cmdLink),
		formatSpec(cmdIDFormatImage, "插入本地图片…", "Insert Image…", cmdImage),
		{
			id:      cmdIDFormatPasteAsMarkdown,
			zh:      "粘贴为 Markdown",
			en:      "Paste as Markdown",
			enabled: commandRegistry.canFormat,
			run:     func(r commandRegistry) { _ = r.state.pasteClipboardAsMarkdown() },
		},
		{
			id:      cmdIDFormatCopyPlain,
			zh:      "复制为纯文本",
			en:      "Copy as Plain Text",
			action:  keybindings.CopyPlain,
			icon:    icons.FileType2,
			enabled: func(r commandRegistry) bool { return canCopyPlain(r.state) },
			run:     func(r commandRegistry) { copyPlain(r.state, documentPlainText(r.state)) },
		},
		{
			id:      cmdIDFormatPastePlain,
			zh:      "粘贴纯文本",
			en:      "Paste as Plain Text",
			action:  keybindings.PastePlain,
			icon:    icons.ClipboardText,
			enabled: commandRegistry.canPastePlain,
			run:     func(r commandRegistry) { _ = pasteClipboardPlain(r.state) },
		},
		formatSpec(cmdIDFormatClear, "清除格式", "Clear Formatting", cmdClear),
	}
}

func commandSpecsTables() []commandSpec {
	return []commandSpec{
		// Table Actions
		tableActionSpec(cmdIDTableRowAbove, "上方插入行", "Insert Row Above", "", "", markdownedit.RowAbove),
		tableActionSpec(cmdIDTableRowBelow, "下方插入行", "Insert Row Below", "", "", markdownedit.RowBelow),
		tableActionSpec(cmdIDTableRowDelete, "删除当前行", "Delete Row", "", "", markdownedit.RowDelete),
		tableActionSpec(cmdIDTableColumnLeft, "左侧插入列", "Insert Column Left", "", "", markdownedit.ColumnLeft),
		tableActionSpec(cmdIDTableColumnRight, "右侧插入列", "Insert Column Right", "", "", markdownedit.ColumnRight),
		tableActionSpec(cmdIDTableColumnDelete, "删除当前列", "Delete Column", "", "", markdownedit.ColumnDelete),
		tableActionSpec(cmdIDTableAlignLeft, "列左对齐", "Align Left", "", "", markdownedit.AlignLeft),
		tableActionSpec(cmdIDTableAlignCenter, "列居中对齐", "Align Center", "", "", markdownedit.AlignCenter),
		tableActionSpec(cmdIDTableAlignRight, "列右对齐", "Align Right", "", "", markdownedit.AlignRight),
		tableActionSpec(cmdIDTableDelete, "删除整张表格", "Delete Table", "", "", markdownedit.TableDelete),
		{
			id:        cmdIDTableFormat,
			icon:      icons.Table,
			zh:        "格式化表格",
			en:        "Format Table",
			paletteZh: "表格：格式化",
			paletteEn: "Table: Format",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.TableFormat, false) },
			runMenu:   func(r commandRegistry) { r.runFormatTableAction(markdownedit.TableFormat) },
		},
		{
			id:        cmdIDTableRowDuplicate,
			icon:      icons.Copy,
			zh:        "复制当前行",
			en:        "Duplicate Row",
			paletteZh: "表格：复制当前行",
			paletteEn: "Table: Duplicate Row",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.RowDuplicate, false) },
		},
		{
			id:        cmdIDTableRowMoveUp,
			icon:      icons.ArrowUp,
			zh:        "上移当前行",
			en:        "Move Row Up",
			paletteZh: "表格：上移当前行",
			paletteEn: "Table: Move Row Up",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.RowMoveUp, false) },
		},
		{
			id:        cmdIDTableRowMoveDown,
			icon:      icons.ArrowDown,
			zh:        "下移当前行",
			en:        "Move Row Down",
			paletteZh: "表格：下移当前行",
			paletteEn: "Table: Move Row Down",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.RowMoveDown, false) },
		},
		tableActionSpec(cmdIDTableSortAsc, "按当前列升序排序", "Sort Column Ascending", "表格：按当前列升序排序", "Table: Sort Column Ascending", markdownedit.ColumnSortAsc),
		tableActionSpec(cmdIDTableSortDesc, "按当前列降序排序", "Sort Column Descending", "表格：按当前列降序排序", "Table: Sort Column Descending", markdownedit.ColumnSortDesc),
		tableActionSpec(cmdIDTableAppendSum, "插入数值合计行 (SUM)", "Append SUM Row", "表格：插入数值合计行 (SUM)", "Table: Append Summary Row (SUM)", markdownedit.TableAppendSumRow),
		tableActionSpec(cmdIDTableAppendAvg, "插入数值均值行 (AVG)", "Append AVG Row", "表格：插入数值均值行 (AVG)", "Table: Append Average Row (AVG)", markdownedit.TableAppendAvgRow),
	}
}

func commandSpecsGenerated() []commandSpec {
	var specs []commandSpec
	// Heading levels (Paragraph + H1..H6)
	headingZH := [7]string{"正文", "一级标题 H1", "二级标题 H2", "三级标题 H3", "四级标题 H4", "五级标题 H5", "六级标题 H6"}
	for i, id := range headingCommandIDs {
		en := "Paragraph"
		if i > 0 {
			en = fmt.Sprintf("Heading %d", i)
		}
		specs = append(specs, formatSpec(id, headingZH[i], en, cmdParagraph+formatCommand(i)))
	}

	// Callouts
	calloutZH := [5]string{"提示", "技巧", "重要", "警告", "注意"}
	for i, id := range calloutCommandIDs {
		name := formatCallouts[i]
		specs = append(specs, formatSpec(id, calloutZH[i]+" [!"+name+"]", "Callout [!"+name+"]", cmdNote+formatCommand(i)))
	}

	// Built-in workbench themes
	for _, t := range readingThemeSpecs {
		themeKey := t.key
		specs = append(specs, commandSpec{
			id:        t.id,
			zh:        t.zh,
			en:        t.en,
			paletteZh: "阅读主题：" + t.zh,
			paletteEn: "Reading Theme: " + t.en,
			icon:      icons.Appearance,
			checked: func(r commandRegistry) bool {
				return themepack.CanonicalKey(r.state.preferences.ReadingTheme) == themeKey
			},
			run: func(r commandRegistry) { r.setReadingTheme(themeKey) },
		})
	}

	// Rich copy publish styles
	for _, s := range richCopyStyleSpecs {
		styleKey := s.key
		specs = append(specs, commandSpec{
			id:       s.id,
			zh:       s.zh,
			en:       s.en,
			keepOpen: true,
			checked: func(r commandRegistry) bool {
				cur := r.state.preferences.RichCopyTheme
				return cur == styleKey || (styleKey == "classic" && cur == "")
			},
			run: func(r commandRegistry) { r.setRichCopyTheme(styleKey) },
		})
	}
	return specs
}
