package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type formatCommand int

const (
	cmdParagraph formatCommand = iota
	cmdHeading1
	cmdHeading2
	cmdHeading3
	cmdHeading4
	cmdHeading5
	cmdHeading6
	cmdPromote
	cmdDemote
	cmdQuote
	cmdBullet
	cmdOrdered
	cmdTask
	cmdToggleTask
	cmdIndent
	cmdOutdent
	cmdAbove
	cmdBelow
	cmdCodeBlock
	cmdMathBlock
	cmdLegacyTable
	cmdTable
	cmdFlowchart
	cmdSequence
	cmdStateDiagram
	cmdClassDiagram
	cmdERDiagram
	cmdPieChart
	cmdRule
	cmdTOC
	cmdFrontMatter
	cmdFootnote
	cmdNote
	cmdTip
	cmdImportant
	cmdWarning
	cmdCaution
	cmdBold
	cmdItalic
	cmdUnderline
	cmdStrike
	cmdSubscript
	cmdSuperscript
	cmdHighlight
	cmdInlineCode
	cmdInlineMath
	cmdLink
	cmdImage
	cmdClear
	cmdUndo
	cmdRedo
	cmdSave
	cmdHeadingCenter
)

var formatCallouts = [...]string{"NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION"}

var formatWrappers = map[formatCommand][2]string{
	cmdBold: {"**", "**"}, cmdItalic: {"*", "*"}, cmdUnderline: {"<u>", "</u>"},
	cmdStrike: {"~~", "~~"}, cmdSubscript: {"<sub>", "</sub>"}, cmdSuperscript: {"<sup>", "</sup>"},
	cmdHighlight: {"==", "=="}, cmdInlineCode: {"`", "`"}, cmdInlineMath: {"$", "$"},
}

func (state *model) onFormatShortcut(event gfx.KeyEvent, action keybindings.Action) gfx.EventResult {
	if result := state.onHTMLFormatShortcut(event, action); result.Handled {
		return result
	}
	if !state.canFormatMarkdown() || state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() {
		return gfx.EventResult{}
	}
	if state.chrome.linkOpen && event.Target != linkInputID {
		return gfx.EventResult{}
	}
	command, ok := formatCommandForAction(action)
	if !ok {
		return gfx.EventResult{}
	}
	switch event.Target {
	case sourceID, richInputID, tableInputID, codeInputID, renderedSelectionID:
	case renderedModeID:
	default:
		return gfx.EventResult{}
	}
	if state.refuseComposingFormat() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.runFormat(command)
	focus := state.focusRequest
	if focus.IsZero() {
		focus = state.formatFocus()
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
}

func formatCommandForAction(action keybindings.Action) (formatCommand, bool) {
	if action == keybindings.None {
		return 0, false
	}
	for command := cmdParagraph; command <= cmdClear; command++ {
		if formatCommandAction(command) == action {
			return command, true
		}
	}
	return 0, false
}

type formatViewTarget struct {
	index, cell  int
	selection    text.Range
	virtual      *renderedVirtualState
	continueLink bool
}

type formatContext struct {
	document          *session.Document
	source            string
	start, end, caret int
	selected          text.Range
	block             markdownedit.Block
	blockFound        bool
	view              formatViewTarget
	continueLink      bool
}

func (state *model) canFormatMarkdown() bool {
	current := state.session.Current()
	return current != nil && !current.ReadOnly() && current.Kind == workspace.MarkdownKind && state.mode != readMode
}

func (state *model) formatFocus() gfx.ID {
	if state.mode == editMode || state.mode == splitMode {
		return sourceID
	}
	switch {
	case state.codeBlock.active:
		return codeInputID
	case state.table.active:
		return tableInputID
	case state.rich.active:
		return richInputID
	}
	return gfx.ID{}
}

func (state *model) formatContext() formatContext {
	current := state.session.Current()
	source := current.Text()
	context := formatContext{document: current, source: source, view: formatViewTarget{index: -1, cell: -1}}
	context.selected = directedCodeSelection(editoradapter.Native(current.Editor))
	if state.stats.Source == source && state.stats.Lines != 0 {
		context.caret = state.stats.ByteAt(current.Editor.Caret())
	} else {
		context.caret = byteOffsetOfRune(source, current.Editor.Caret())
	}
	if state.mode == renderedMode {
		index, input := state.renderedStructureInput()
		if input != nil {
			context.view.index, context.view.selection = index, directedCodeSelection(input)
			context.view.virtual = state.rich.virtualState()
			visible := input.String()
			rich := &state.rich
			switch {
			case state.codeBlock.active:
				context.block, context.blockFound = state.codeBlock.block, true
				context.caret = formatCodeOffset(source, state.codeBlock.block.Code, input.Caret())
			case state.table.active:
				context.block, context.blockFound = state.table.block, true
				context.view.cell = state.table.row*state.parsed.Blocks[index].Columns + state.table.column
				context.caret = markdownedit.CellSourceOffset(source, state.table.cell, byteOffsetOfRune(visible, input.Caret()))
			case rich.virtual:
				context.caret = rich.virtualBlock.start + byteOffsetOfRune(visible, input.Caret())
			case rich.active:
				context.block, context.blockFound = rich.block, true
				if rich.revealState.active != nil {
					context.caret = revealSelection(rich.revealState.active, input).Head
				} else {
					context.caret = rich.block.CaretSourceOffsetIn(source, byteOffsetOfRune(visible, input.Caret()))
				}
			}
			context.selected = formatCaretRange(source, context.caret)
		} else if state.selection.active && state.selection.editable {
			context.caret = state.selection.start
		}
	} else {
		blocks := state.preview.sourceBlocks
		if len(blocks) == 0 || state.preview.layoutKey.source != source {
			blocks = markdownedit.Parse([]byte(source))
		}
		for _, block := range blocks {
			if block.End > 0 && context.caret >= markdownedit.FormatLineStart(source, block.Start) && context.caret <= formatLineEnd(source, block.End) {
				context.block, context.blockFound = block, true
				break
			}
		}
	}
	context.start, context.end = markdownedit.FormatLineStart(source, context.caret), formatLineEnd(source, context.caret)
	if context.blockFound {
		context.start, context.end = markdownedit.FormatLineStart(source, context.block.Start), formatLineEnd(source, context.block.End)
		if context.block.Kind == markdownedit.FencedCode && !context.block.Code.Math {
			context.start = markdownedit.FormatLineStart(source, context.block.Code.Start-1)
			context.end = formatLineEnd(source, context.block.Code.End)
		}
	}
	if virtual := context.view.virtual; virtual != nil {
		context.start, context.end = markdownedit.FormatLineStart(source, virtual.start), virtual.end-len(virtual.suffix)
	}
	return context
}

func formatCodeOffset(source string, code markdownedit.CodeBody, caret int) int {
	position := code.Start
	for caret > 0 && position < code.End {
		if strings.HasPrefix(source[position:], "\r\n") {
			position += 2
		} else {
			_, size := utf8.DecodeRuneInString(source[position:code.End])
			position += size
		}
		caret--
	}
	return position
}

func formatLineEnd(source string, offset int) int {
	end := sourceLineEnd(source, max(0, min(offset, len(source))))
	if end > 0 && source[end-1] == '\r' {
		end--
	}
	return end
}

func formatCaretRange(source string, at int) text.Range {
	position := utf8.RuneCountInString(source[:max(0, min(at, len(source)))])
	return text.Range{Start: position, End: position}
}

var markdownBlockPrefix = regexp.MustCompile(`^(?:#{1,6}(?:[ \t]+|$)|>[ \t]?|(?:[-+*]|[0-9]{1,9}[.)])[ \t]+(?:\[[ xX]\][ \t]+)?)`)

var atxClosing = regexp.MustCompile(`[ \t]+#+[ \t]*$`)

func splitFormatPrefix(line string) (indent, prefix, body string) {
	body = strings.TrimLeft(line, " \t")
	indent = line[:len(line)-len(body)]
	prefix = markdownBlockPrefix.FindString(body)
	body = body[len(prefix):]
	return
}

func formatHeadingLevel(prefix string) int {
	return len(prefix) - len(strings.TrimLeft(prefix, "#"))
}

func (state *model) currentFormatHeading() int {
	if !state.canFormatMarkdown() {
		return 0
	}
	if state.mode == renderedMode && state.rich.active && state.rich.index >= 0 && state.rich.index < len(state.parsed.Blocks) && state.rich.block.Kind == markdownedit.Heading {
		return state.parsed.Blocks[state.rich.index].Level
	}
	current := state.session.Current()
	source := current.Text()
	if state.mode == renderedMode {
		return 0
	}
	caret := byteOffsetOfRune(source, current.Editor.Caret())
	_, prefix, _ := splitFormatPrefix(source[markdownedit.FormatLineStart(source, caret):formatLineEnd(source, caret)])
	return formatHeadingLevel(prefix)
}

func (state *model) runFormat(command formatCommand) {
	if state.canFormatHTML() {
		state.runHTMLFormat(command)
		return
	}
	if !state.canFormatMarkdown() || state.refuseComposingFormat() {
		return
	}
	state.chrome.headingMenuOpen = false
	if state.chrome.linkOpen {
		state.dismissLinkEditor()
		if command == cmdLink {
			return
		}
	}
	if command == cmdSave {
		state.saveActive(false)
		return
	}
	if command == cmdUndo || command == cmdRedo {
		state.formatHistory(command == cmdUndo)
		return
	}
	if state.mode == renderedMode && state.selection.active && state.runRenderedInline(command) {
		return
	}
	if state.mode == renderedMode && !state.rich.active && !state.table.active && !state.codeBlock.active && !(state.selection.active && state.selection.editable) {
		if !state.ensureMarkdownCommandTarget() {
			state.runNativeMarkdownFormat(command)
			return
		}
	}
	if !state.flushCardDraft() {
		return
	}
	if _, inline := formatWrappers[command]; inline || command == cmdLink || command == cmdClear || command == cmdImage {
		if state.mode == renderedMode {
			state.prepareInlineShortcut()
		}
		state.formatInline(command)
		return
	}
	context := state.formatContext()
	switch {
	case command == cmdHeadingCenter:
		state.toggleHeadingCenter(context)
	case command <= cmdTask:
		state.formatBlockPrefix(context, command)
	case command == cmdToggleTask:
		if context.block.Task {
			mark := context.block.TaskStart + 1
			value := "x"
			if context.block.Checked {
				value = " "
			}
			state.commitFormat(context, mark, mark+1, value, context.caret, context.start, context.block.Kind, -1)
		}
	case command == cmdIndent || command == cmdOutdent:
		if state.mode == renderedMode && state.rich.active {
			state.focusRequest = state.indentRenderedList(command == cmdOutdent).Focus
		} else {
			state.indentFormatSource(context, command == cmdOutdent)
		}
	case command == cmdLegacyTable:
		state.insertFormatTable(2, 2)
	case command == cmdTable:
		state.insertFormatTable(3, 3)
	default:
		state.insertFormatBlock(context, command)
	}
}

func (state *model) toggleHeadingCenter(context formatContext) {
	if state.mode != renderedMode || !context.blockFound || context.block.Kind != markdownedit.Heading {
		return
	}
	start, end, centered := markdownsyntax.CenterHeadingMarkerRange([]byte(context.source), context.start, context.end)
	value := markdownsyntax.CenterHeadingMarker
	if centered {
		value = ""
	} else {
		start, end = context.end, context.end
		lineStart := markdownedit.FormatLineStart(context.source, context.block.Start)
		lineEnd := formatLineEnd(context.source, lineStart)
		if closing := atxClosing.FindStringIndex(context.source[lineStart:lineEnd]); closing != nil {
			start, end = lineStart+closing[0], lineStart+closing[0]
		}
	}
	state.commitFormat(context, start, end, value, context.caret, context.block.Start, markdownedit.Heading, -1)
}

func (state *model) indentFormatSource(context formatContext, outdent bool) {
	patch, body, err := markdownedit.PatchListIndent([]byte(context.source), context.block, outdent)
	if err != nil {
		return
	}
	caret := body + max(0, context.caret-context.block.Start)
	state.commitFormat(context, patch.Start, patch.End, patch.Text, caret, 0, "", -1)
}

func (state *model) formatBlockPrefix(context formatContext, command formatCommand) {
	if context.block.IsCard() {
		return
	}
	source, start := context.source, context.start
	if context.blockFound && (context.block.Kind == markdownedit.FencedCode || context.block.Kind == markdownedit.Table || context.block.Kind == markdownedit.Raw) {
		return
	}
	if state.mode != renderedMode && (!context.blockFound || context.block.Kind != markdownedit.Heading) {
		start = markdownedit.FormatLineStart(source, context.caret)
	}
	end := formatLineEnd(source, start)
	indent, prefix, body := splitFormatPrefix(source[start:end])
	level := formatHeadingLevel(prefix)
	setext := context.blockFound && context.block.Kind == markdownedit.Heading && level == 0 && context.end > end
	if setext {
		if strings.HasPrefix(strings.TrimSpace(source[end:context.end]), "=") {
			level = 1
		} else {
			level = 2
		}
		end = context.end
	}
	if command == cmdPromote || command == cmdDemote {
		if command == cmdPromote {
			level = max(1, level-1)
		} else {
			level = (level + 1) % 7
		}
		command = cmdParagraph + formatCommand(level)
	}
	next, kind := "", markdownedit.Paragraph
	switch command {
	case cmdHeading1, cmdHeading2, cmdHeading3, cmdHeading4, cmdHeading5, cmdHeading6:
		next, kind = strings.Repeat("#", int(command-cmdParagraph))+" ", markdownedit.Heading
	case cmdQuote:
		next, kind = "> ", markdownedit.Quote
	case cmdBullet:
		next, kind = "- ", markdownedit.ListItem
	case cmdOrdered:
		next, kind = "1. ", markdownedit.ListItem
	case cmdTask:
		next, kind = "- [ ] ", markdownedit.ListItem
	}
	if !setext && (prefix == next && command != cmdQuote || command == cmdTask && context.block.Task) {
		return
	}
	if command == cmdQuote && strings.HasPrefix(prefix, ">") {
		next, kind = "", markdownedit.Paragraph
	}
	if kind != markdownedit.Heading && context.blockFound && context.block.Kind == markdownedit.Heading {
		markerStart, markerEnd, found := markdownsyntax.CenterHeadingMarkerRange([]byte(source), start, end)
		bodyStart := start + len(indent) + len(prefix)
		if found && markerStart >= bodyStart {
			body = body[:markerStart-bodyStart] + body[markerEnd-bodyStart:]
		}
	}
	if level > 0 && !setext && kind != markdownedit.Heading {
		body = atxClosing.ReplaceAllString(body, "")
	}
	if kind == markdownedit.Heading || kind == markdownedit.Paragraph {
		if context.block.List != nil {
			indent = ""
		}
	}
	value := indent + next + body
	caret := start + len(indent+next) + min(len(body), max(0, context.caret-start-len(indent+prefix)))
	if !setext && value != source[start:end] && strings.HasSuffix(source[start:end], body) {
		end -= len(body)
		value = indent + next
	}
	state.commitFormat(context, start, end, value, caret, start, kind, -1)
}

func (state *model) insertFormatTable(rows, columns int) {
	if !state.canFormatMarkdown() || state.refuseComposingFormat() || rows < 1 || columns < 1 || rows > 6 || columns > 6 {
		return
	}
	context := state.formatContext()
	newline := context.document.Newline()
	var header strings.Builder
	for column := 1; column <= columns; column++ {
		fmt.Fprintf(&header, "| %s %d ", state.local("列", "Column"), column)
	}
	value := header.String() + "|" + newline + strings.Repeat("| --- ", columns) + "|"
	value += strings.Repeat(newline+strings.Repeat("|     ", columns)+"|", rows-1)
	start, end, before, after := formatInsertion(context)
	at := start + len(before)
	state.commitFormat(context, start, end, before+value+after, at+2, at, markdownedit.Table, 0)
}

func formatInsertion(context formatContext) (start, end int, before, after string) {
	newline := context.document.Newline()
	if strings.TrimSpace(context.source[context.start:context.end]) == "" {
		if context.start > 0 {
			previousEnd := context.start - 1
			previousStart := markdownedit.FormatLineStart(context.source, previousEnd)
			if strings.TrimSpace(context.source[previousStart:previousEnd]) != "" {
				before = newline
			}
		}
		return context.start, context.end, before, formatBlockSuffix(context.source[context.end:], newline)
	}
	return context.end, context.end, newline + newline, formatBlockSuffix(context.source[context.end:], newline)
}

func formatBlockSuffix(rest, newline string) string {
	if rest == "" {
		return ""
	}
	if strings.HasPrefix(rest, newline) {
		after, _ := strings.CutPrefix(rest, newline)
		if strings.TrimSpace(after) == "" || strings.TrimSpace(after[:formatLineEnd(after, 0)]) == "" {
			return ""
		}
		return newline
	}
	return newline + newline
}

func (state *model) insertFormatBlock(context formatContext, command formatCommand) {
	source, newline := context.source, context.document.Newline()
	start, end, before, after := formatInsertion(context)
	value, kind, offset := "", markdownedit.Kind(""), 0
	switch command {
	case cmdCodeBlock:
		body := ""
		if context.block.Kind != markdownedit.FencedCode && context.block.Kind != markdownedit.Table && context.block.Kind != markdownedit.Raw {
			start, end, before = context.start, context.end, ""
			after = formatBlockSuffix(source[end:], newline)
			body = source[start:end]
			if context.block.Editable && context.block.Kind != markdownedit.Paragraph && !strings.ContainsAny(body, "\r\n") {
				_, _, body = splitFormatPrefix(body)
			}
			if state.mode != renderedMode && context.selected.Start != context.selected.End {
				from, to := min(context.selected.Start, context.selected.End), max(context.selected.Start, context.selected.End)
				selectionStart, selectionEnd := byteOffsetOfRune(source, from), byteOffsetOfRune(source, to)
				start, end = markdownedit.FormatLineStart(source, selectionStart), formatLineEnd(source, selectionEnd)
				if selectionEnd == markdownedit.FormatLineStart(source, selectionEnd) && selectionEnd > start {
					end = formatLineEnd(source, selectionEnd-len(newline))
				}
				body, after = source[start:end], formatBlockSuffix(source[end:], newline)
			}
		}
		fence := "```"
		for strings.Contains(body, fence) {
			fence += "`"
		}
		value, kind, offset = fence+newline+body+newline+fence, markdownedit.FencedCode, len(fence+newline)
	case cmdMathBlock:
		value, kind, offset = "$$"+newline+newline+"$$", markdownedit.FencedCode, len("$$"+newline)
	case cmdFlowchart, cmdSequence, cmdStateDiagram, cmdClassDiagram, cmdERDiagram, cmdPieChart:
		starter, _ := mermaidTemplateBody(command, newline)
		opening := "```mermaid" + newline
		value, kind, offset = opening+starter+newline+"```", markdownedit.FencedCode, len(opening)
	case cmdRule:
		value = "---"
	case cmdTOC:
		value = "[TOC]"
	case cmdAbove, cmdBelow:
		if command == cmdAbove {
			start, end, before, after = context.start, context.start, "", ""
			value = newline + newline
		} else {
			start = context.end
			separation := 0
			for separation < 2 && strings.HasPrefix(source[start:], newline) {
				start += len(newline)
				separation++
			}
			end, before, after = start, strings.Repeat(newline, 2-separation), ""
			if start < len(source) {
				value = newline + newline
			}
		}
		kind = markdownedit.Paragraph
	case cmdFrontMatter:
		if _, exists := markdownsyntax.Metadata(source); exists {
			return
		}
		start, end, before, after = 0, 0, "", ""
		value = strings.Join([]string{"---", "title: ", "date: ", "---", "", ""}, newline)
		offset = len("---" + newline + "title: ")
		kind = markdownedit.FrontMatter
	case cmdFootnote:
		state.insertFormatFootnote(context)
		return
	default:
		if command < cmdNote || command > cmdCaution {
			return
		}
		value = "> [!" + formatCallouts[command-cmdNote] + "]" + newline + "> " + state.local("内容", "Content")
	}
	at := start + len(before)
	state.commitFormat(context, start, end, before+value+after, at+offset, at, kind, -1)
}

func (state *model) insertFormatFootnote(context formatContext) {
	source, newline := context.source, context.document.Newline()
	start := context.caret
	if context.block.Kind == markdownedit.FencedCode || context.block.Kind == markdownedit.Table || context.block.IsCard() {
		start = context.end
	}
	if frontEnd := formatLineEnd(source, start); start < frontEnd && source[start] == '\r' {
		start = frontEnd
	}
	number := 1
	for strings.Contains(source, "[^"+strconv.Itoa(number)+"]") {
		number++
	}
	ref := "[^" + strconv.Itoa(number) + "]"
	gap := newline + newline
	if strings.HasSuffix(source, gap) || source == "" {
		gap = ""
	} else if strings.HasSuffix(source, newline) {
		gap = newline
	}
	if start == len(source) && gap == "" {
		gap = newline + newline
	}
	value := ref + source[start:] + gap + ref + ": " + state.local("脚注", "Footnote") + newline
	state.commitFormat(context, start, len(source), value, start+len(ref), start, "", -1)
}
