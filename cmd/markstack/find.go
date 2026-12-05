package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const maxDocumentMatches = 10000

type renderedMatch struct {
	block      int
	start, end int
	cell       int
	cellStart  int
}

func (state *model) openDocumentFind() {
	if current := state.session.Current(); current != nil {
		switch {
		case current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind:
			selection := current.Editor.Selection()
			value := current.Text()
			state.findScope = text.Span{Start: byteOffsetOfRune(value, selection.Start), End: byteOffsetOfRune(value, selection.End)}
		case current.Kind == workspace.MarkdownKind && (state.mode == editMode || state.mode == splitMode):
			selection := current.Editor.Selection()
			value := current.Text()
			state.findScope = text.Span{Start: byteOffsetOfRune(value, selection.Start), End: byteOffsetOfRune(value, selection.End)}
		case current.Kind == workspace.MarkdownKind && state.mode == renderedMode && state.selection.active:
			a, b := state.selection.sourceSelection.Range()
			state.findScope = text.Span{Start: a, End: b}
		case current.Kind == workspace.MarkdownKind && state.mode == renderedMode && state.rich.active:
			if sel, ok := state.markdownCommandSelection(app.TextEvent{}); ok && sel.Anchor != sel.Head {
				a, b := sel.Range()
				state.findScope = text.Span{Start: a, End: b}
			} else {
				state.findScope = text.Span{}
			}
		default:
			state.findScope = text.Span{}
		}
		state.findSelectedOnly = false
	}
	state.findOpen = true
	state.findDocument = 0
	state.headingMenuOpen = false
	state.focusRequest = findInputID
}

func (state *model) sourceIndentAvailable() bool {
	current := state.session.Current()
	return current != nil && !current.ReadOnly() && state.mode == editMode && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind)
}

func (state *model) sourceRegexReplaceAvailable() bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		return false
	}
	if state.mode == editMode && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		return true
	}
	return current.Kind == workspace.MarkdownKind && (state.mode == editMode || state.mode == splitMode)
}

func (state *model) renderedMarkdownReplaceAvailable() bool {
	current := state.session.Current()
	return current != nil && !current.ReadOnly() && state.mode == renderedMode && current.Kind == workspace.MarkdownKind
}

func (state *model) documentReplaceAvailable() bool {
	return state.sourceRegexReplaceAvailable() || state.renderedMarkdownReplaceAvailable()
}

func (state *model) syncDocumentFind() {
	if !state.findOpen {
		return
	}
	current := state.session.Current()
	if current == nil {
		return
	}
	query, source := state.findEditor.String(), current.Text()
	if state.findDeferred && state.pendingCompositionFocus() == (gfx.ID{}) {
		// The last answer skipped source-backed results because composition owned
		// the keyboard. With composition finished, answer the query fully.
		state.findDeferred = false
		state.findDocument = 0
	}
	if state.findDocument == current.ID && state.findQuery == query && state.findSource == source && state.findMode == state.mode &&
		state.findAppliedRegex == state.findRegex && state.findAppliedCase == state.findCaseSensitive && state.findAppliedScope == state.findSelectedOnly {
		if state.findPositionDeferred {
			state.selectDocumentMatch()
		}
		return
	}
	state.findDocument, state.findQuery, state.findSource = current.ID, query, source
	state.findAppliedRegex, state.findAppliedCase, state.findAppliedScope = state.findRegex, state.findCaseSensitive, state.findSelectedOnly
	state.findIndex = 0
	state.findMatches = state.findMatches[:0]
	state.findEnds = state.findEnds[:0]
	state.findVisual = state.findVisual[:0]
	state.sourceLocation = nil
	if state.findError != "" && state.message == state.findError {
		state.message = ""
	}
	state.findError = ""
	state.findDeferred = false
	state.findPositionDeferred = false
	if query == "" {
		state.findMode = state.mode
		return
	}
	if state.sourceRegexReplaceAvailable() {
		pattern := query
		if !state.findRegex {
			pattern = regexp.QuoteMeta(pattern)
		}
		if !state.findCaseSensitive {
			pattern = "(?i)" + pattern
		}
		matcher, err := regexp.Compile(pattern)
		if err != nil {
			state.findError = "正则表达式无效: " + err.Error()
			state.message = state.findError
			state.findMode = state.mode
			return
		}
		indices := matcher.FindAllStringIndex(source, maxDocumentMatches+1)
		if len(indices) > maxDocumentMatches {
			state.findError = "匹配过多，请缩小搜索范围"
			state.message = state.findError
			state.findMode = state.mode
			return
		}
		for _, pair := range indices {
			if pair[0] == pair[1] || state.findSelectedOnly && (pair[0] < state.findScope.Start || pair[1] > state.findScope.End) {
				continue
			}
			state.findMatches = append(state.findMatches, pair[0])
			state.findEnds = append(state.findEnds, pair[1])
		}
		state.findMode = state.mode
		state.selectDocumentMatch()
		return
	}
	if current.Kind == workspace.RichHTMLKind && state.mode != editMode {
		state.html.sync(current)
		for index, block := range state.html.parsed.Blocks {
			for offset := 0; offset <= len(block.Visible)-len(query); {
				found := strings.Index(block.Visible[offset:], query)
				if found < 0 {
					break
				}
				offset += found
				if !state.appendVisualFindMatch(renderedMatch{block: index, start: offset, end: offset + len(query)}) {
					return
				}
				offset += len(query)
			}
		}
		state.findMode = state.mode
		state.selectDocumentMatch()
		return
	}
	if state.mode == renderedMode || state.mode == readMode {
		state.syncMarkdownSourceFind(source, query)
		if state.pendingCompositionFocus() != (gfx.ID{}) && len(state.findMatches) > 0 {
			allHidden := true
			for _, m := range state.findVisual {
				if m.block >= 0 {
					allHidden = false
					break
				}
			}
			if allHidden {
				state.findDeferred = true
				state.findMatches = nil
				state.findEnds = nil
				state.findVisual = nil
			}
		}
		state.findMode = state.mode
		state.selectDocumentMatch()
		return
	}

	state.findMode = state.mode
	for offset := 0; offset <= len(source)-len(query); {
		found := strings.Index(source[offset:], query)
		if found < 0 {
			break
		}
		offset += found
		if len(state.findMatches) >= maxDocumentMatches {
			state.rejectExcessiveFindMatches()
			return
		}
		state.findMatches = append(state.findMatches, offset)
		offset += len(query)
	}
	state.selectDocumentMatch()
}

func (state *model) rejectExcessiveFindMatches() {
	state.findMatches = state.findMatches[:0]
	state.findEnds = state.findEnds[:0]
	state.findVisual = state.findVisual[:0]
	state.findError = "匹配过多，请缩小搜索范围"
	state.message = state.findError
	state.findMode = state.mode
}

func (state *model) appendVisualFindMatch(match renderedMatch) bool {
	if len(state.findMatches) >= maxDocumentMatches {
		state.rejectExcessiveFindMatches()
		return false
	}
	state.findMatches = append(state.findMatches, len(state.findMatches))
	state.findVisual = append(state.findVisual, match)
	return true
}

// closeDocumentFind closes the find bar and reports which control owns the
// next keystroke. A rendered match becomes the active native block so typing
// continues at the jump target instead of being dropped on an invisible view.
func (state *model) closeDocumentFind() gfx.ID {
	state.syncDocumentFind()
	state.findOpen = false
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		return focus
	}
	current := state.session.Current()
	if current == nil {
		return gfx.ID{}
	}
	if current.Kind == workspace.MarkdownKind && state.mode == renderedMode && state.findMode == renderedMode && len(state.findMatches) > 0 {
		index := max(0, min(state.findIndex, len(state.findMatches)-1))
		if state.focusMarkdownInlineSource(state.findMatches[index], state.findEnds[index]) {
			if state.rich.active {
				return richInputID
			}
			if state.table.active {
				return tableInputID
			}
			if state.codeBlock.active {
				return codeInputID
			}
			return renderedModeID
		}
	}

	if state.mode == editMode || state.mode == splitMode {
		return sourceID
	}
	if state.mode == renderedMode {
		focus, blockIndex := gfx.ID{}, -1
		switch {
		case current.Kind == workspace.RichHTMLKind && state.html.active:
			if state.html.blockIndex >= 0 && state.html.blockIndex < len(state.html.blockY) && state.html.rect.Height > 0 {
				top := state.html.blockY[state.html.blockIndex]
				if top-state.html.scroll < 42 || top-state.html.scroll > state.html.rect.Height-60 {
					state.html.scroll = max(0, min(top-80, max(0, state.html.height-state.html.rect.Height)))
				}
			}
			return htmlInputID
		case state.rich.active:
			focus, blockIndex = richInputID, state.rich.index
		case state.codeBlock.active:
			focus, blockIndex = codeInputID, state.codeBlock.renderedIndex
		case state.table.active:
			focus, blockIndex = tableInputID, state.table.renderedIndex
		}
		if blockIndex >= 0 && blockIndex < len(state.preview.blocks) && state.previewRect.Height > 0 {
			top := state.preview.blocks[blockIndex].top + 46
			if top-state.previewScroll < 42 || top-state.previewScroll > state.previewRect.Height-60 {
				state.previewScroll = max(0, top-80)
			}
		}
		return focus
	}
	return gfx.ID{}
}

func (state *model) compileActiveFindRegex() *regexp.Regexp {
	if !state.findRegex || state.findQuery == "" {
		return nil
	}
	pattern := state.findQuery
	if !state.findCaseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	return re
}

func expandFindRegexReplacement(re *regexp.Regexp, matchedText, template string) string {
	if re == nil || strings.IndexByte(template, '$') < 0 {
		return template
	}
	sub := re.FindStringSubmatchIndex(matchedText)
	if len(sub) == 0 {
		return template
	}
	return string(re.ExpandString(nil, template, matchedText, sub))
}

func (state *model) stepDocumentFind(direction int) {
	if len(state.findMatches) == 0 {
		return
	}
	state.findIndex = (state.findIndex + direction + len(state.findMatches)) % len(state.findMatches)
	state.selectDocumentMatch()
}

func (state *model) replaceDocumentMatches(all bool) {
	if !state.findOpen || !state.documentReplaceAvailable() {
		return
	}
	current := state.session.Current()
	if !state.pendingCompositionFocus().IsZero() {
		return
	}
	if !state.flushCardDraft() {
		return
	}
	state.syncDocumentFind()
	if state.findError != "" || len(state.findMatches) == 0 || state.findDocument != current.ID || state.findSource != current.Text() {
		return
	}
	before := current.Text()
	replacement := state.replaceEditor.String()
	if strings.IndexByte(replacement, 0) >= 0 {
		state.message = "替换文本包含 NUL 字节，已取消"
		return
	}
	prevIndex := state.findIndex
	if state.renderedMarkdownReplaceAvailable() {
		state.replaceRenderedMarkdownMatches(current, before, replacement, all)
		if !all && len(state.findMatches) > 0 {
			state.findIndex = min(prevIndex, len(state.findMatches)-1)
			state.selectDocumentMatch()
		}
		return
	}
	regexMatcher := state.compileActiveFindRegex()
	if all {
		normalized := normalizeDocumentNewlines(replacement, current.Newline())
		var result strings.Builder
		var expandedList []string
		projected := int64(len(before))
		for index, start := range state.findMatches {
			end := state.findEnds[index]
			exp := expandFindRegexReplacement(regexMatcher, before[start:end], normalized)
			expandedList = append(expandedList, exp)
			projected += int64(len(exp) - (end - start))
		}
		if projected < 0 || projected > workspace.MaxDocumentSize || !current.FitsSavedSize(int(projected)) {
			state.message = "替换结果超过 16 MiB，已取消"
			return
		}
		result.Grow(int(projected))
		previous := 0
		for index, start := range state.findMatches {
			result.WriteString(before[previous:start])
			result.WriteString(expandedList[index])
			previous = state.findEnds[index]
		}
		result.WriteString(before[previous:])
		if result.String() == before {
			return
		}
		current.Editor.ReplaceRange(text.Range{Start: 0, End: current.Editor.RuneCount()}, result.String())
		if state.findSelectedOnly {
			state.findScope.End += len(result.String()) - len(before)
		}
	} else {
		index := state.findIndex
		start, end := state.findMatches[index], state.findEnds[index]
		normalized := expandFindRegexReplacement(regexMatcher, before[start:end], normalizeDocumentNewlines(replacement, current.Newline()))
		if !current.FitsSavedSize(len(before) - (end - start) + len(normalized)) {
			state.message = "替换结果超过 16 MiB，已取消"
			return
		}
		if err := current.EditRange(start, end, normalized); err != nil {
			state.message = err.Error()
			return
		}
		if state.findSelectedOnly {
			state.findScope.End += len(current.Text()) - len(before)
		}
	}
	if current.Kind == workspace.MarkdownKind {
		state.rich = renderedEditor{}
		state.table = tableEditor{}
		state.codeBlock = codeBlockEditor{}
		state.selection = renderedSelection{}
		state.parseEditableMarkdown(current.Text())
	}
	state.syncDocumentFind()
	if !all && len(state.findMatches) > 0 {
		state.findIndex = min(prevIndex, len(state.findMatches)-1)
		state.selectDocumentMatch()
	}
}

func normalizeDocumentNewlines(value, newline string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if newline == "\r\n" {
		normalized = strings.ReplaceAll(normalized, "\n", "\r\n")
	}
	return normalized
}

func (state *model) replaceRenderedMarkdownMatch(buf []byte, start, end int, visual renderedMatch, replacement, newline string) ([]byte, bool, string) {
	if start < 0 || end < start || end > len(buf) {
		return nil, false, "替换区间无效"
	}
	if visual.block >= 0 && visual.block < len(state.parsed.Blocks) {
		block := state.parsed.Blocks[visual.block]
		switch block.Kind {
		case markdown.Table:
			if strings.ContainsAny(replacement, "\r\n|") {
				return nil, false, "表格单元格替换不能包含换行或未转义的 |"
			}
		case markdown.Code:
		default:
			if strings.ContainsAny(replacement, "\r\n") {
				return nil, false, "排版态替换暂不支持插入换行"
			}
			r := command.InsertText(buf, editing.TextSelection(start, end), replacement, newline)
			if r.Err == nil {
				if len(r.Patches) == 0 {
					return buf, true, ""
				}
				return command.Apply(buf, r.Patches), true, ""
			}
			return nil, false, r.Err.Error()
		}
	}
	out := make([]byte, 0, len(buf)-(end-start)+len(replacement))
	out = append(out, buf[:start]...)
	out = append(out, replacement...)
	out = append(out, buf[end:]...)
	return out, true, ""
}

func (state *model) replaceRenderedMarkdownMatches(current *session.Document, before, replacement string, all bool) {
	newline := current.Newline()
	normalized := normalizeDocumentNewlines(replacement, newline)
	if !all {
		index := state.findIndex
		if index < 0 || index >= len(state.findMatches) || index >= len(state.findEnds) {
			return
		}
		start, end := state.findMatches[index], state.findEnds[index]
		visual := renderedMatch{block: -1}
		if index < len(state.findVisual) {
			visual = state.findVisual[index]
		}
		next, ok, reason := state.replaceRenderedMarkdownMatch([]byte(before), start, end, visual, normalized, newline)
		if !ok {
			state.message = reason
			return
		}
		if string(next) == before {
			return
		}
		if !current.FitsSavedSize(len(next)) {
			state.message = "替换结果超过 16 MiB，已取消"
			return
		}
		patches := command.Diff([]byte(before), next)
		if len(patches) == 0 {
			return
		}
		docPatches := make([]session.Patch, len(patches))
		for i, p := range patches {
			docPatches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
		}
		beforeSel := runeSelection([]byte(before), editing.TextSelection(start, end))
		afterCaret := utf8.RuneCount(next[:min(len(next), start+len(normalized))])
		if err := current.ApplyPatches(docPatches, beforeSel, text.Range{Start: afterCaret, End: afterCaret}); err != nil {
			state.message = err.Error()
			return
		}
		if state.findSelectedOnly {
			state.findScope.End += len(next) - len(before)
		}
		state.message = ""
	} else {
		type spanItem struct {
			start, end int
			visual     renderedMatch
		}
		var items []spanItem
		lastEnd := 0
		for i, start := range state.findMatches {
			if i >= len(state.findEnds) {
				break
			}
			end := state.findEnds[i]
			if start < lastEnd || end <= start {
				continue
			}
			visual := renderedMatch{block: -1}
			if i < len(state.findVisual) {
				visual = state.findVisual[i]
			}
			items = append(items, spanItem{start: start, end: end, visual: visual})
			lastEnd = end
		}
		buf := []byte(before)
		replaced, skipped := 0, 0
		for i := len(items) - 1; i >= 0; i-- {
			item := items[i]
			exp := expandFindRegexReplacement(state.compileActiveFindRegex(), string(buf[item.start:item.end]), normalized)
			nextBuf, ok, _ := state.replaceRenderedMarkdownMatch(buf, item.start, item.end, item.visual, exp, newline)
			if !ok {
				skipped++
				continue
			}
			buf = nextBuf
			replaced++
		}
		if replaced == 0 || string(buf) == before {
			if skipped > 0 {
				state.message = "无可安全替换的匹配（已跳过只读或表格边界匹配）"
			}
			return
		}
		if !current.FitsSavedSize(len(buf)) {
			state.message = "替换结果超过 16 MiB，已取消"
			return
		}
		current.Editor.ReplaceRange(text.Range{Start: 0, End: current.Editor.RuneCount()}, string(buf))
		if state.findSelectedOnly {
			state.findScope.End += len(buf) - len(before)
		}
		if skipped > 0 {
			state.message = fmt.Sprintf("已替换 %d 处（跳过 %d 处不安全匹配）", replaced, skipped)
		} else {
			state.message = ""
		}
	}
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.selection = renderedSelection{}
	state.parseEditableMarkdown(current.Text())
	state.syncDocumentFind()
}

func (state *model) selectDocumentMatch() {
	if len(state.findMatches) == 0 {
		state.findPositionDeferred = false
		return
	}
	if state.pendingCompositionFocus() != (gfx.ID{}) {
		// Marked text owns the keyboard: scrolling a match into view would also
		// scroll the composing editor away and drop the focus it still owns.
		state.findPositionDeferred = true
		return
	}
	state.findPositionDeferred = false
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.findMode != editMode && state.mode == state.findMode {
		match := state.findVisual[state.findIndex]
		if match.block < len(state.html.blockY) && state.html.rect.Height > 0 {
			top := state.html.blockY[match.block]
			if top-state.html.scroll < 42 || top-state.html.scroll > state.html.rect.Height-60 {
				state.html.scroll = max(0, min(top-80, max(0, state.html.height-state.html.rect.Height)))
			}
		}
		return
	}
	if (state.findMode == renderedMode || state.findMode == readMode) && state.mode == state.findMode && len(state.findVisual) > 0 {
		match := state.findVisual[state.findIndex]
		if match.block < 0 || state.mode == readMode {
			state.revealSourceLocation(state.findMatches[state.findIndex], state.findEnds[state.findIndex], "已展开匹配位置的原文")
		} else {
			state.sourceLocation = nil
		}
		if match.block >= 0 && match.block < len(state.preview.blocks) && state.previewRect.Height > 0 {
			top := state.renderedFindMatchTop(match)
			if top-state.previewScroll < 42 || top-state.previewScroll > state.previewRect.Height-60 {
				state.previewScroll = max(0, top-80)
			}
		}
		return
	}
	current := state.session.Current()
	if current != nil && current.Kind == workspace.MarkdownKind && (state.mode == renderedMode || state.mode == readMode) {
		return
	}
	source := current.Text()
	start := state.findMatches[state.findIndex]
	end := start + len(state.findQuery)
	if state.sourceRegexReplaceAvailable() && state.findIndex < len(state.findEnds) {
		end = state.findEnds[state.findIndex]
	}
	current.Editor.SetSelection(text.Range{
		Start: utf8.RuneCountInString(source[:start]), End: utf8.RuneCountInString(source[:end]),
	})
}

func (state *model) renderedFindMatchTop(match renderedMatch) float32 {
	block := &state.preview.blocks[match.block]
	top := block.top + 46
	if block.kind == markdown.Table && len(block.table.columns) > 0 {
		row := match.cell / len(block.table.columns)
		if row >= 0 && row < len(block.table.rows) {
			for _, height := range block.table.rows[:row] {
				top += height
			}
		}
	}
	return top
}

func findCommand(canvas *gfx.Canvas, id gfx.ID, caption, label string, bounds ui.Rect, active, enabled bool, palette colors, action func()) {
	if icon, ok := captionIcon(caption); ok {
		iconButton(canvas, id, icon, "", label, bounds, active, !enabled, palette, action)
		return
	}
	if enabled {
		labeledButton(canvas, id, caption, label, bounds, active, palette, action)
		return
	}
	canvas.LabelCenter(caption, bounds, gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: palette.muted})
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Disabled: true})
}

func (state *model) paintDocumentFind(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	state.findRect = ui.Rect{}
	if !state.findOpen || bounds.Width < 180 {
		return
	}
	replaceable := state.documentReplaceAvailable()
	width := min(float32(448), bounds.Width-24)
	height := float32(44)
	if replaceable {
		height = 80
	}
	bar := ui.Rect{X: bounds.X + bounds.Width - width - 14, Y: bounds.Y + 8, Width: width, Height: height}
	state.findRect = bar
	canvas.PushLayer(7)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, bar)
	controlsWidth := float32(132)
	if replaceable {
		controlsWidth = 186
	}
	field := ui.Rect{X: bar.X + 8, Y: bar.Y + 8, Width: bar.Width - controlsWidth, Height: 28}
	findTheme := theme
	findTheme.Metrics.FontSizeM = palette.textSize(12)
	if state.findError != "" {
		findTheme.Input = palette.danger
	}
	query := state.findEditor.String()
	focused := canvas.Focused() == findInputID
	components.PaintInput(canvas, findTheme, field, components.InputSnapshot{
		ID: findInputID, Label: "文内查找", Value: query, Placeholder: state.local("查找当前文档…", "Find in document…"),
		Focused: focused, PlatformEditing: focused && query != "", ShowCaret: focused && query == "",
	})
	count := "0/0"
	if len(state.findMatches) > 0 {
		count = strconv.Itoa(state.findIndex+1) + "/" + strconv.Itoa(len(state.findMatches))
	}
	canvas.LabelCenter(count, ui.Rect{X: field.X + field.Width + 4, Y: bar.Y + 8, Width: 40, Height: 28}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
	x := field.X + field.Width + 46
	button(canvas, findPreviousID, "↑", ui.Rect{X: x, Y: bar.Y + 9, Width: 24, Height: 26}, false, palette, func() { state.stepDocumentFind(-1) })
	button(canvas, findNextID, "↓", ui.Rect{X: x + 26, Y: bar.Y + 9, Width: 24, Height: 26}, false, palette, func() { state.stepDocumentFind(1) })
	if replaceable {
		labeledButton(canvas, findCaseID, "Aa", "区分大小写", ui.Rect{X: x + 52, Y: bar.Y + 9, Width: 24, Height: 26}, state.findCaseSensitive, palette, func() { state.findCaseSensitive = !state.findCaseSensitive })
		labeledButton(canvas, findRegexID, ".*", "正则表达式", ui.Rect{X: x + 78, Y: bar.Y + 9, Width: 24, Height: 26}, state.findRegex, palette, func() { state.findRegex = !state.findRegex })
		button(canvas, findCloseID, "×", ui.Rect{X: x + 104, Y: bar.Y + 9, Width: 24, Height: 26}, false, palette, func() {
			state.focusRequest = state.closeDocumentFind()
		})
		replaceField := ui.Rect{X: bar.X + 8, Y: bar.Y + 44, Width: bar.Width - 166, Height: 28}
		focused := canvas.Focused() == replaceInputID
		components.PaintInput(canvas, findTheme, replaceField, components.InputSnapshot{
			ID: replaceInputID, Label: "替换文本", Value: state.replaceEditor.String(), Placeholder: state.local("替换为…", "Replace with…"),
			Focused: focused, PlatformEditing: focused && state.replaceEditor.String() != "", ShowCaret: focused && state.replaceEditor.String() == "",
		})
		left := replaceField.X + replaceField.Width + 6
		findCommand(canvas, findScopeID, "选区", "仅在选区中查找", ui.Rect{X: left, Y: bar.Y + 45, Width: 36, Height: 26}, state.findSelectedOnly, state.findScope.Start < state.findScope.End, palette, func() {
			state.findSelectedOnly = !state.findSelectedOnly
		})
		findCommand(canvas, replaceOneID, "替换", "替换当前匹配", ui.Rect{X: left + 38, Y: bar.Y + 45, Width: 52, Height: 26}, false, len(state.findMatches) > 0 && state.findError == "", palette, func() { state.replaceDocumentMatches(false) })
		findCommand(canvas, replaceAllID, "全部", "替换所有匹配", ui.Rect{X: left + 92, Y: bar.Y + 45, Width: 52, Height: 26}, false, len(state.findMatches) > 0 && state.findError == "", palette, func() { state.replaceDocumentMatches(true) })
	} else {
		button(canvas, findCloseID, "×", ui.Rect{X: x + 52, Y: bar.Y + 9, Width: 24, Height: 26}, false, palette, func() {
			state.focusRequest = state.closeDocumentFind()
		})
	}
}
