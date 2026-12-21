package main

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

var (
	slashItems = controlTree.Sub(page, controlTree.Name("slash-items"))
	slashSize  = controlTree.Sub(page, controlTree.Name("slash-table-size"))
)

type slashMenu struct {
	documentID, index, start int
	selected, rows, columns  int
	scroll, maxRows          int
	rect                     ui.Rect
	query                    string
	typed                    bool
	preview                  previewView
	previewDoc               markdown.Document
	previewSource            string
	previewRect              ui.Rect
	gridDragging             bool
}

const slashCommandAI = -1

func (state *model) slashTargetRange() (int, int, bool) {
	if s, e, ok := state.m2ParagraphRange(); ok {
		return s, e, true
	}
	rich, current := &state.rich, state.session.Current()
	if current == nil || state.mode != renderedMode || !rich.active || rich.input == nil || rich.source != current.Text() || rich.documentID != current.ID || rich.block.IsCard() {
		return 0, 0, false
	}
	if rich.block.Kind != markdownedit.Paragraph && rich.block.Kind != markdownedit.ListItem && rich.block.Kind != markdownedit.Quote {
		return 0, 0, false
	}
	start, end := rich.block.Start, rich.block.End
	if rich.virtual {
		start, end = rich.virtualBlock.start, rich.virtualBlock.end-len(rich.virtualBlock.suffix)
	}
	if start < 0 || end < start || end > len(rich.source) {
		return 0, 0, false
	}
	if !rich.virtual && rich.block.Kind == markdownedit.Paragraph {
		if start != 0 && rich.source[start-1] != '\n' {
			return 0, 0, false
		}
		end += len(rich.source[end:]) - len(strings.TrimLeft(rich.source[end:], " \t"))
		if end != len(rich.source) && rich.source[end] != '\r' && rich.source[end] != '\n' {
			return 0, 0, false
		}
	}
	return start, end, true
}

func isSlashTriggerPunct(r rune) bool {
	switch r {
	case '。', '，', '：', '；', '！', '？', '、', '（', '【', '「', '『', '《':
		return true
	default:
		return false
	}
}

func offsetInsideBacktickCodeSpan(raw string, pos int) bool {
	if pos < 0 {
		return false
	}
	if pos > len(raw) {
		pos = len(raw)
	}
	openTicks := 0
	for i := 0; i < pos; {
		if raw[i] == '\\' && openTicks == 0 {
			i += 2
			continue
		}
		if raw[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < len(raw) && raw[i+run] == '`' {
			run++
		}
		end := i + run
		if openTicks == 0 {
			if end > pos {
				return false
			}
			openTicks = run
		} else if run == openTicks {
			openTicks = 0
		}
		i = end
	}
	return openTicks > 0
}

func (rich *renderedEditor) slashInsideInlineCode(current *session.Document, beforePrefix string) bool {
	if rich == nil || !rich.active || rich.input == nil {
		return false
	}
	committed := rich.input.CommittedString()
	if current == nil || rich.virtual || rich.source != current.Text() || rich.block.Start < 0 || rich.block.End > len(rich.source) || rich.block.End < rich.block.Start {
		return offsetInsideBacktickCodeSpan(committed, len(beforePrefix))
	}
	raw := rich.source[rich.block.Start:rich.block.End]
	if !strings.ContainsRune(raw, '`') {
		return false
	}
	if raw == rich.block.Visible {
		return offsetInsideBacktickCodeSpan(raw, len(beforePrefix))
	}
	if rich.block.Visible == committed {
		locator := rich.readOnlyLocator(rich.documentID, rich.source)
		bi := locator.BlockAt(rich.block.Start)
		if bi >= 0 && bi < len(locator.Blocks) && locator.Blocks[bi].Visible == committed {
			srcPos := locator.VisibleToSource(bi, len(beforePrefix)) - rich.block.Start
			return offsetInsideBacktickCodeSpan(raw, srcPos)
		}
	}
	return offsetInsideBacktickCodeSpan(raw, len(raw))
}

func extractSlashTypedQuery(val string) (beforePrefix, query string, ok bool) {
	idx := strings.LastIndexByte(val, '/')
	if idx < 0 {
		return "", "", false
	}
	after := val[idx+1:]
	if strings.ContainsAny(after, " \t\r\n/") {
		return "", "", false
	}
	if idx == 0 {
		return "", after, true
	}
	prev, size := utf8.DecodeLastRuneInString(val[:idx])
	if prev == ' ' {
		return val[:idx-size], after, true
	}
	if isSlashTriggerPunct(prev) {
		return val[:idx], after, true
	}
	return "", "", false
}

func checkTypedSlash(state *model) {
	if state == nil || state.rich.input == nil || state.rich.input.CompositionActive() || state.pendingCompositionFocus() != (gfx.ID{}) {
		return
	}
	value := state.rich.input.String()
	beforePrefix, query, ok := extractSlashTypedQuery(value)
	if !ok || query != "" {
		return
	}
	if state.rich.slashInsideInlineCode(state.session.Current(), beforePrefix) {
		return
	}
	state.startSlashMenu(false)
}

func (state *model) startSlashMenu(shortcut bool) gfx.EventResult {
	start, _, ok := state.slashTargetRange()
	if !ok || state.pendingCompositionFocus() != (gfx.ID{}) {
		return gfx.EventResult{}
	}
	if state.rich.input.CompositionActive() {
		return gfx.EventResult{}
	}
	value := state.rich.input.String()
	sel := state.rich.input.Selection()
	beforePrefix, _, typedSlash := extractSlashTypedQuery(value)
	if typedSlash && state.rich.slashInsideInlineCode(state.session.Current(), beforePrefix) {
		typedSlash = false
	}
	if !shortcut && (!typedSlash || sel.Start != sel.End || sel.End != state.rich.input.RuneCount()) {
		return gfx.EventResult{}
	}
	if shortcut && (sel.Start != sel.End || sel.End != state.rich.input.RuneCount()) {
		typedSlash = false
	}
	state.slash = slashMenu{documentID: state.rich.documentID, index: state.rich.index, start: start, rows: 2, columns: 2, typed: typedSlash}
	state.chrome.headingMenuOpen = false
	state.invalidator.Invalidate()
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

type slashSection uint8

const (
	slashSectionBasic slashSection = iota
	slashSectionLists
	slashSectionMedia
	slashSectionTechnical
)

var slashOrderedIDs = [...]string{
	// 基础排版 (Basic Blocks)
	"h1", "h2", "h3", "code", "rule", "toc", "frontmatter",
	// 列表与引用 (Lists & Quotes)
	"bullet", "ordered", "task", "quote", "callout", "footnote",
	// 表格与媒体 (Tables & Media)
	"table", "image",
	// 公式与图表 (Math & Diagrams)
	"math", "mermaid-flowchart", "mermaid-sequence", "mermaid-state", "mermaid-class", "mermaid-er", "mermaid-pie", "mermaid-mindmap", "mermaid-gantt", "mermaid-gitgraph", "mermaid-timeline", "mermaid-journey", "mermaid-xychart", "mermaid-quadrant",
}

func slashSectionOfCommand(command int) slashSection {
	if command == slashCommandAI || command < 0 || command >= len(slashCommands) {
		return slashSectionTechnical
	}
	switch slashCommands[command].id {
	case "h1", "h2", "h3", "code", "rule", "toc", "frontmatter":
		return slashSectionBasic
	case "bullet", "ordered", "task", "quote", "callout", "footnote":
		return slashSectionLists
	case "table", "image":
		return slashSectionMedia
	default:
		return slashSectionTechnical
	}
}

func slashSectionTitle(state *model, sec slashSection) string {
	switch sec {
	case slashSectionBasic:
		return state.local("基础排版", "Basic Blocks")
	case slashSectionLists:
		return state.local("列表与引用", "Lists & Quotes")
	case slashSectionMedia:
		return state.local("表格与媒体", "Tables & Media")
	default:
		return state.local("公式与图表", "Math & Diagrams")
	}
}

func slashIconForCommand(command int) gfx.Icon {
	if command == slashCommandAI {
		return icons.Sparkles
	}
	if command < 0 || command >= len(slashCommands) {
		return icons.Pilcrow
	}
	cmd := slashCommands[command]
	switch cmd.id {
	case "h1":
		return icons.Heading1
	case "h2":
		return icons.Heading2
	case "h3":
		return icons.Heading3
	case "toc":
		return icons.OutlineList
	default:
		return cmd.icon
	}
}

func isTableSlashCommand(command int) bool {
	return command >= 0 && command < len(slashCommands) && slashCommands[command].id == "table"
}

func groupedSlashIndices() []int {
	seen := make([]bool, len(slashCommands))
	order := make([]int, 0, len(slashCommands))
	for _, wantID := range slashOrderedIDs {
		for idx, spec := range slashCommands {
			if !seen[idx] && spec.id == wantID {
				seen[idx] = true
				order = append(order, idx)
				break
			}
		}
	}
	for idx := range slashCommands {
		if !seen[idx] {
			order = append(order, idx)
		}
	}
	return order
}

func (state *model) slashMatches() []int {
	menu := &state.slash
	start, _, ok := state.slashTargetRange()
	if menu.documentID == 0 || !ok || menu.documentID != state.rich.documentID || menu.index != state.rich.index || menu.start != start {
		state.slash = slashMenu{}
		return nil
	}
	query := menu.query
	if menu.typed {
		_, parsedQ, found := extractSlashTypedQuery(state.rich.input.CommittedString())
		if !found {
			state.slash = slashMenu{}
			return nil
		}
		query = parsedQ
	}
	query = strings.ToLower(strings.TrimSpace(query))
	queryChanged := query != menu.query && menu.typed
	if queryChanged {
		menu.selected, menu.scroll, menu.query = 0, 0, query
	}
	var matches []int
	for _, index := range groupedSlashIndices() {
		command := slashCommands[index]
		if query == "" || strings.Contains(command.label, query) || strings.Contains(strings.ToLower(command.en), query) || strings.Contains(command.keywords, query) || strings.Contains(strings.ToLower(command.syntax), query) {
			matches = append(matches, index)
		}
	}
	if state.ai.aiEnabled() && (menu.typed || state.rich.input.CommittedString() == "") && (query == "" || strings.Contains("ai", query) || strings.Contains("助手", query)) {
		matches = append(matches, slashCommandAI)
		if queryChanged && query != "" {
			menu.selected = len(matches) - 1
		}
	}
	menu.selected = min(menu.selected, max(0, len(matches)-1))
	return matches
}

func (state *model) onSlashKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	matches := state.slashMatches()
	menu := &state.slash
	if menu.documentID == 0 || event.Target != richInputID || state.pendingCompositionFocus() != (gfx.ID{}) {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyTab:
		state.slash = slashMenu{}
		return gfx.EventResult{Repaint: true}
	case gfx.KeyEscape:
		state.slash = slashMenu{}
	case gfx.KeyEnter:
		if len(matches) > 0 {
			return state.insertSlashCommand(matches[menu.selected])
		}
	case gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight:
		if len(matches) == 0 {
			break
		}
		delta := 1
		if event.Key == gfx.KeyUp || event.Key == gfx.KeyLeft {
			delta = -1
		}
		if isTableSlashCommand(matches[menu.selected]) && (event.Key == gfx.KeyLeft || event.Key == gfx.KeyRight) {
			menu.columns = min(12, max(1, menu.columns+delta))
		} else if isTableSlashCommand(matches[menu.selected]) && event.Modifiers == gfx.ModifierShift {
			menu.rows = min(20, max(1, menu.rows+delta))
		} else if event.Key == gfx.KeyUp || event.Key == gfx.KeyDown {
			menu.selected = (menu.selected + delta + len(matches)) % len(matches)
			visRows := menu.maxRows
			if visRows <= 0 {
				visRows = 8
			}
			if menu.selected < menu.scroll {
				menu.scroll = menu.selected
			} else if menu.selected >= menu.scroll+visRows {
				menu.scroll = menu.selected - visRows + 1
			}
		}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
}

func (state *model) slashTextEvent(event vivaapp.TextEvent) bool {
	if state.slash.documentID == 0 || state.slash.typed {
		return false
	}
	menu := &state.slash
	if event.Kind == vivaapp.TextInsert && !event.HasReplacement {
		if !strings.ContainsAny(event.Text, "\r\n") && len(menu.query)+len(event.Text) <= 120 {
			menu.query += event.Text
			menu.selected, menu.scroll = 0, 0
		}
		return true
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextDeleteBackward {
		_, size := utf8.DecodeLastRuneInString(menu.query)
		menu.query = menu.query[:len(menu.query)-size]
		menu.selected, menu.scroll = 0, 0
		return true
	}
	return false
}

func (state *model) insertSlashCommand(command int) gfx.EventResult {
	if command == slashCommandAI {
		return state.aiCtrl().openAISlash()
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if current := state.session.Current(); current != nil && state.rich.active && !state.rich.virtual &&
		state.rich.documentID == current.ID && state.rich.source == current.Text() &&
		!state.rich.imeState.pendingCross && state.rich.input != nil && state.rich.input.CommittedString() != state.rich.block.Visible {
		if _, composing := state.rich.input.Composition(); !composing {
			state.syncRendered(current)
		}
	}
	start, end, ok := state.slashTargetRange()
	if !ok || state.pendingCompositionFocus() != (gfx.ID{}) {
		return result
	}
	current, menu := state.session.Current(), state.slash
	newline := current.Newline()
	prefix := ""
	index := state.rich.index
	if menu.typed {
		committed := state.rich.input.CommittedString()
		if beforeText, _, found := extractSlashTypedQuery(committed); found && strings.TrimSpace(beforeText) != "" {
			rawPrefix, prefixOK := slashRawPrefix(current.Text(), &state.rich, start, committed, beforeText)
			if !prefixOK {
				state.slash = slashMenu{}
				return result
			}
			prefix = rawPrefix + newline + newline
			index++
		} else if state.rich.block.Kind == markdownedit.ListItem || state.rich.block.Kind == markdownedit.Quote {
			lineStart := formatLineStart(current.Text(), start)
			start = lineStart
		}
	} else if state.rich.input.String() != "" {
		start, prefix, index = end, newline+newline, index+1
	}
	var replacement string
	var target *renderedVirtualState
	caret := 0
	switch slashCommands[command].id {
	case "table":
		replacement = buildMarkdownTable(state.local, menu.rows, menu.columns, newline)
	case "code":
		replacement = "```" + newline + newline + "```"
	case "quote", "task":
		kind := markdownedit.Quote
		replacement = "> "
		if slashCommands[command].id == "task" {
			kind, replacement = markdownedit.ListItem, "- [ ] "
		}
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: kind, start: position, end: position, insert: replacement}
	case "rule", "image":
		replacement = "---"
		if slashCommands[command].id == "image" {
			markup, err := pickMarkdownImageMarkup(state, current, start, end, prefix, newline+newline, true)
			if err != nil {
				state.message = err.Error()
				return result
			}
			if markup == "" {
				if state.imageHost.batch != nil {
					state.slash = slashMenu{}
				}
				return result
			}
			replacement = markup
		}
		replacement += newline + newline
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position, insert: newline + newline}
		index++
	case "h1", "h2", "h3":
		hashes := "#"
		if slashCommands[command].id == "h2" {
			hashes = "##"
		} else if slashCommands[command].id == "h3" {
			hashes = "###"
		}
		replacement = hashes + " "
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.Heading, start: position, end: position, insert: replacement}
	case "math":
		replacement = "$$" + newline + "E = mc^2" + newline + "$$"
	case "callout":
		replacement = "> [!NOTE]" + newline + "> "
	case "footnote":
		ref := "[^" + strconv.Itoa(nextFootnoteNumber(current.Text())) + "]"
		replacement = ref + newline + newline + ref + ": "
		previewAfter := current.Text()[:start] + prefix + replacement + current.Text()[end:]
		previewBlocks := markdownedit.Parse([]byte(previewAfter))
		defOffset := start + len(prefix) + len(ref+newline+newline)
		placedInDef := false
		for _, b := range previewBlocks {
			if b.Start == defOffset && b.Editable {
				index++
				caret = utf8.RuneCountInString(b.Visible)
				placedInDef = true
				break
			}
		}
		if !placedInDef {
			caret = utf8.RuneCountInString(ref)
		}
	case "frontmatter":
		return insertSlashFrontmatter(state, current, menu, start, end, newline)
	case "bullet", "ordered":
		replacement = "- "
		if slashCommands[command].id == "ordered" {
			replacement = "1. "
		}
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.ListItem, start: position, end: position, insert: replacement}
	case "toc":
		replacement = "[TOC]" + newline + newline
		position := start + len(prefix) + len(replacement)
		target = &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: position, insert: newline + newline}
		index++
	default:
		if body, ok := mermaidTemplateForSlashID(slashCommands[command].id, newline); ok {
			replacement = "```mermaid" + newline + body + newline + "```"
		} else {
			return result
		}
	}
	state.slash = slashMenu{}
	if state.applyM2Patch(start, end, prefix+replacement, index, caret, state.rich.input.Caret(), target) {
		result.Focus = state.focusRequest
	}
	return result
}

func insertSlashFrontmatter(state *model, current *session.Document, menu slashMenu, start, end int, newline string) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	src := current.Text()
	cleaned := ""
	if menu.typed && state.rich.input != nil {
		committed := state.rich.input.CommittedString()
		if beforeText, _, found := extractSlashTypedQuery(committed); found && strings.TrimSpace(beforeText) != "" {
			rawPrefix, ok := slashRawPrefix(src, &state.rich, start, committed, beforeText)
			if !ok {
				state.slash = slashMenu{}
				return result
			}
			cleaned = rawPrefix
		}
	} else if state.rich.input != nil && state.rich.input.String() != "" && start < end {
		cleaned = src[start:end]
	}

	state.slash = slashMenu{}
	minStart := 0
	bom := ""
	if strings.HasPrefix(src, "\ufeff") {
		minStart = 3
		bom = "\ufeff"
	}
	repStart, repEnd := start, end
	if cleaned == "" {
		if repEnd == len(src) && repStart > minStart {
			hadTrailingNL := false
			for repStart > minStart && (src[repStart-1] == '\n' || src[repStart-1] == '\r') {
				hadTrailingNL = true
				repStart--
			}
			if repStart > minStart && hadTrailingNL {
				cleaned = newline
			}
		} else if repStart > minStart {
			for repEnd < len(src) && (src[repEnd] == '\r' || src[repEnd] == '\n') {
				repEnd++
			}
		}
	}

	if _, exists := markdownsyntax.Metadata(src); exists {
		if repStart != repEnd || src[repStart:repEnd] != cleaned {
			state.deactivateRenderedView(current)
			pos := utf8.RuneCountInString(src[:repStart])
			afterPos := pos + utf8.RuneCountInString(cleaned)
			_ = current.EditRange(repStart, repEnd, cleaned, session.RangeEditSelection{
				Before: text.Range{Start: pos, End: pos},
				After:  text.Range{Start: afterPos, End: afterPos},
			})
			state.parseEditableMarkdown(current.Text())
		}
		state.message = state.local("文档已包含 YAML 属性头", "Document already has YAML Front Matter")
		state.focusRequest = renderedModeID
		result.Focus = renderedModeID
		state.invalidator.Invalidate()
		return result
	}

	body := src[:repStart] + cleaned + src[repEnd:]
	if bom != "" {
		body = strings.TrimPrefix(body, bom)
	}
	body = strings.TrimLeft(body, "\r\n")
	fm := "---" + newline + "title: " + newline + "tags: []" + newline + "---" + newline + newline
	nextSrc := bom + fm + body
	if body == "" {
		nextSrc = bom + fm
	}
	beforeSel := current.Editor.Selection()
	caretPos := utf8.RuneCountInString(bom + "---" + newline + "title: ")
	state.deactivateRenderedView(current)
	if err := current.EditRange(0, len(src), nextSrc, session.RangeEditSelection{
		Before: beforeSel,
		After:  text.Range{Start: caretPos, End: caretPos},
	}); err != nil {
		state.message = err.Error()
		return result
	}
	state.parseEditableMarkdown(current.Text())
	state.focusRequest = renderedModeID
	result.Focus = renderedModeID
	state.invalidator.Invalidate()
	return result
}
