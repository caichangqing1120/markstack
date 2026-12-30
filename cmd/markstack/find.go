package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/docfind"
	"markstack/internal/markdownview"
	"markstack/internal/richedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const maxDocumentMatches = docfind.MaxDocumentMatches

var findWholeWordID = controlTree.ID(page, "find-whole-word")

type renderedMatch struct {
	block      int
	start, end int
	cell       int
	cellStart  int
}

func (find *findController) compositionFocus() gfx.ID {
	if _, composing := find.input.Editor.Composition(); composing {
		return findInputID
	}
	if _, composing := find.replaceInput.Editor.Composition(); composing {
		return replaceInputID
	}
	return gfx.ID{}
}

func openDocumentFind(state *model) {
	if current := state.session.Current(); current != nil {
		if !state.find.open {
			state.find.origin = state.currentReferenceAnchor()
			state.find.originSelection = current.Editor.Selection()
			state.find.originScroll = state.source.ScrollY()
		}
		switch {
		case current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind:
			selection := current.Editor.Selection()
			value := current.Editor.CommittedString()
			state.find.scope = text.Span{Start: byteOffsetOfRune(value, selection.Start), End: byteOffsetOfRune(value, selection.End)}
		case current.Kind == workspace.MarkdownKind && (state.mode == editMode || state.mode == splitMode):
			selection := current.Editor.Selection()
			value := current.Editor.CommittedString()
			state.find.scope = text.Span{Start: byteOffsetOfRune(value, selection.Start), End: byteOffsetOfRune(value, selection.End)}
		case current.Kind == workspace.MarkdownKind && state.mode == renderedMode && state.selection.active:
			a, b := state.selection.sourceSelection.Range()
			state.find.scope = text.Span{Start: a, End: b}
		case current.Kind == workspace.MarkdownKind && state.mode == renderedMode && state.rich.active:
			if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok && sel.Anchor != sel.Head {
				a, b := sel.Range()
				state.find.scope = text.Span{Start: a, End: b}
			} else {
				state.find.scope = text.Span{}
			}
		case current.Kind == workspace.MarkdownKind && state.mode == readMode && !state.reading.Selection.Empty() && readingSelectionValid(&state.reading, state.mode, state.session.Current()):
			selection := readingHighlight(&state.reading)
			blocks := state.preview.sourceBlocks
			a, b, prefix, suffix, ok := markdownview.SelectionSourceRange([]byte(current.Text()), blocks, markdownview.Mapping(&state.parsed, blocks), selection.first, selection.last, selection.firstOffset, selection.lastOffset)
			state.find.scope = text.Span{}
			if ok && prefix == "" && suffix == "" {
				state.find.scope = text.Span{Start: a, End: b}
			}
		case current.Kind == workspace.RichHTMLKind && state.mode == editMode:
			selection := current.Editor.Selection()
			value := current.Editor.CommittedString()
			state.find.scope = text.Span{Start: byteOffsetOfRune(value, selection.Start), End: byteOffsetOfRune(value, selection.End)}
		case current.Kind == workspace.RichHTMLKind && state.mode != editMode && state.html.active && state.html.input != nil:
			state.find.scope = text.Span{}
			if state.html.blockIndex >= 0 && state.html.blockIndex < len(state.html.parsed.Blocks) {
				block := state.html.parsed.Blocks[state.html.blockIndex]
				selection := state.html.input.Selection()
				source := []byte(current.Editor.CommittedString())
				a, ea := richedit.SourceOffset(source, block, byteOffsetOfRune(block.Visible, selection.Start))
				b, eb := richedit.SourceOffset(source, block, byteOffsetOfRune(block.Visible, selection.End))
				if ea == nil && eb == nil {
					state.find.scope = text.Span{Start: a, End: b}
				}
			}
		default:
			state.find.scope = text.Span{}
		}
		state.find.selectedOnly = false
		state.find.engine.ScopeValid = state.find.scope.Start < state.find.scope.End
		state.find.engine.ScopeDocument = current.ID
		state.find.engine.Source = current.Editor.CommittedString()
	}
	state.find.open = true
	state.find.engine.Document = 0
	state.chrome.headingMenuOpen = false
	state.focusRequest = findInputID
}

func sourceIndentAvailable(mode viewMode, current *session.Document) bool {
	return current != nil && !current.ReadOnly() && mode == editMode && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind)
}

func sourceRegexReplaceAvailable(mode viewMode, current *session.Document) bool {
	if current == nil || current.ReadOnly() {
		return false
	}
	if mode == editMode && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		return true
	}
	return current.Kind == workspace.MarkdownKind && (mode == editMode || mode == splitMode)
}

func renderedMarkdownReplaceAvailable(mode viewMode, current *session.Document) bool {
	return current != nil && !current.ReadOnly() && mode == renderedMode && current.Kind == workspace.MarkdownKind
}

func documentReplaceAvailable(mode viewMode, current *session.Document) bool {
	return sourceRegexReplaceAvailable(mode, current) || renderedMarkdownReplaceAvailable(mode, current)
}

func syncDocumentFind(state *model) {
	if !state.find.open {
		return
	}
	current := state.session.Current()
	if current == nil {
		return
	}
	query, source := state.find.input.Editor.CommittedString(), current.Editor.CommittedString()
	if state.find.engine.ScopeDocument != current.ID {
		state.find.engine.ScopeValid = false
	} else if state.find.engine.ScopeValid && state.find.engine.Source != source {
		state.find.scope, state.find.engine.ScopeValid = reconcileFindScope(state.find.engine.Source, source, state.find.scope)
	}
	if state.find.engine.Deferred && state.pendingCompositionFocus() == (gfx.ID{}) {
		// The last answer skipped source-backed results because composition owned
		// the keyboard. With composition finished, answer the query fully.
		state.find.engine.Deferred = false
		state.find.engine.Document = 0
	}
	if state.find.engine.Document == current.ID && state.find.engine.Query == query && state.find.engine.Source == source && state.find.mode == state.mode &&
		state.find.engine.AppliedRegex == state.find.regex && state.find.engine.AppliedCase == state.find.caseSensitive && state.find.engine.AppliedScope == state.find.selectedOnly && state.find.engine.AppliedWord == state.find.engine.WholeWord {
		if state.find.engine.PositionDeferred {
			selectDocumentMatch(state)
		}
		return
	}
	state.find.engine.Document, state.find.engine.Query, state.find.engine.Source = current.ID, query, source
	state.find.engine.AppliedRegex, state.find.engine.AppliedCase, state.find.engine.AppliedScope = state.find.regex, state.find.caseSensitive, state.find.selectedOnly
	state.find.engine.AppliedWord = state.find.engine.WholeWord
	state.find.index = 0
	state.find.matches = state.find.matches[:0]
	state.find.engine.Ends = state.find.engine.Ends[:0]
	state.find.visual = state.find.visual[:0]
	state.sourceLocation.clearIfClean(&state.sourceLocation)
	if state.find.err != "" && state.message == state.find.err {
		state.message = ""
	}
	state.find.err = ""
	state.find.engine.Deferred = false
	state.find.engine.PositionDeferred = false
	if state.find.selectedOnly && !state.find.engine.ScopeValid {
		state.find.err = state.local("查找选区已失效，请重新选择范围", "Search selection expired; select a new range")
		state.message = state.find.err
		state.find.mode = state.mode
		return
	}
	if query == "" {
		state.find.mode = state.mode
		return
	}
	findRanges, ok := documentFindRanges(state, query)
	if !ok {
		return
	}
	if sourceRegexReplaceAvailable(state.mode, state.session.Current()) {
		indices, ok := findRanges(source)
		if !ok {
			return
		}
		for _, pair := range indices {
			if pair[0] == pair[1] || state.find.selectedOnly && (pair[0] < state.find.scope.Start || pair[1] > state.find.scope.End) {
				continue
			}
			state.find.matches = append(state.find.matches, pair[0])
			state.find.engine.Ends = append(state.find.engine.Ends, pair[1])
		}
		state.find.mode = state.mode
		selectDocumentMatch(state)
		return
	}
	if current.Kind == workspace.RichHTMLKind && state.mode != editMode {
		state.html.sync(current)
		for index, block := range state.html.parsed.Blocks {
			matches, ok := findRanges(block.Visible)
			if !ok {
				return
			}
			for _, pair := range matches {
				if state.find.selectedOnly {
					a, ea := richedit.SourceOffset([]byte(source), block, pair[0])
					b, eb := richedit.SourceOffset([]byte(source), block, pair[1])
					if ea != nil || eb != nil || a < state.find.scope.Start || b > state.find.scope.End {
						continue
					}
				}
				if !state.find.appendVisualMatch(renderedMatch{block: index, start: pair[0], end: pair[1]}, state.local, state.mode) {
					state.message = state.find.err
					return
				}
			}
		}
		state.find.mode = state.mode
		selectDocumentMatch(state)
		return
	}
	if state.mode == renderedMode || state.mode == readMode {
		syncMarkdownSourceFind(state, source, findRanges)
		if state.pendingCompositionFocus() != (gfx.ID{}) && len(state.find.matches) > 0 {
			allHidden := true
			for _, m := range state.find.visual {
				if m.block >= 0 {
					allHidden = false
					break
				}
			}
			if allHidden {
				state.find.engine.Deferred = true
				state.find.matches = nil
				state.find.engine.Ends = nil
				state.find.visual = nil
			}
		}
		state.find.mode = state.mode
		selectDocumentMatch(state)
		return
	}

	state.find.mode = state.mode
	matches, ok := findRanges(source)
	if !ok {
		return
	}
	for _, pair := range matches {
		if state.find.selectedOnly && (pair[0] < state.find.scope.Start || pair[1] > state.find.scope.End) {
			continue
		}
		state.find.matches = append(state.find.matches, pair[0])
		state.find.engine.Ends = append(state.find.engine.Ends, pair[1])
	}
	selectDocumentMatch(state)
}

func (find *findController) rejectExcessiveMatches(local func(string, string) string, mode viewMode) string {
	find.matches = find.matches[:0]
	find.engine.Ends = find.engine.Ends[:0]
	find.visual = find.visual[:0]
	find.err = local("匹配过多，请缩小搜索范围", "Too many matches; narrow the search scope")
	find.mode = mode
	return find.err
}

func (find *findController) appendVisualMatch(match renderedMatch, local func(string, string) string, mode viewMode) bool {
	if len(find.matches) >= maxDocumentMatches {
		find.rejectExcessiveMatches(local, mode)
		return false
	}
	find.matches = append(find.matches, len(find.matches))
	find.visual = append(find.visual, match)
	return true
}

// closeDocumentFind closes the find bar and reports which control owns the
// next keystroke. A rendered match becomes the active native block so typing
// continues at the jump target instead of being dropped on an invisible view.
func closeDocumentFind(state *model) gfx.ID {
	if focus := state.find.compositionFocus(); !focus.IsZero() {
		return focus
	}
	syncDocumentFind(state)
	state.find.open = false
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		return focus
	}
	current := state.session.Current()
	if current == nil {
		return gfx.ID{}
	}
	if current.Kind == workspace.MarkdownKind && state.mode == renderedMode && state.find.mode == renderedMode && len(state.find.matches) > 0 {
		index := max(0, min(state.find.index, len(state.find.matches)-1))
		if state.focusMarkdownInlineSource(state.find.matches[index], state.find.engine.Ends[index]) {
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

func (state *findController) compileActiveFindRegex() *regexp.Regexp {
	if !state.regex || state.engine.Query == "" {
		return nil
	}
	pattern := state.engine.Query
	if !state.caseSensitive {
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

func (find *findController) step(direction int) (gfx.ID, bool) {
	if focus := find.compositionFocus(); !focus.IsZero() {
		return focus, false
	}
	if len(find.matches) == 0 {
		return gfx.ID{}, false
	}
	find.index = (find.index + direction + len(find.matches)) % len(find.matches)
	return gfx.ID{}, true
}

func replaceDocumentMatches(state *model, all bool) {
	if !state.find.open || !documentReplaceAvailable(state.mode, state.session.Current()) {
		return
	}
	if focus := state.find.compositionFocus(); !focus.IsZero() {
		state.focusRequest = focus
		return
	}
	current := state.session.Current()
	if !state.pendingCompositionFocus().IsZero() {
		return
	}
	if !state.flushCardDraft() {
		return
	}
	syncDocumentFind(state)
	if state.find.err != "" || len(state.find.matches) == 0 || state.find.engine.Document != current.ID || state.find.engine.Source != current.Text() {
		return
	}
	before := current.Text()
	replacement := state.find.replaceInput.Editor.CommittedString()
	if strings.IndexByte(replacement, 0) >= 0 {
		state.message = state.local("替换文本包含 NUL 字节，已取消", "Replacement text contains a NUL byte; canceled")
		return
	}
	prevIndex := state.find.index
	if renderedMarkdownReplaceAvailable(state.mode, state.session.Current()) {
		message, changed := state.find.replaceRenderedMarkdownMatches(current, state.parsed.Blocks, before, replacement, all, state.effectiveLocale())
		if changed || message != "" {
			state.message = message
		}
		if changed {
			state.rich = renderedEditor{}
			state.table = tableEditor{}
			state.codeBlock = codeBlockEditor{}
			state.selection = renderedSelection{}
			state.parseEditableMarkdown(current.Text())
			syncDocumentFind(state)
		}
		if !all && len(state.find.matches) > 0 {
			state.find.index = min(prevIndex, len(state.find.matches)-1)
			selectDocumentMatch(state)
		}
		return
	}
	regexMatcher := state.find.compileActiveFindRegex()
	if all {
		normalized := normalizeDocumentNewlines(replacement, current.Newline())
		var result strings.Builder
		var expandedList []string
		projected := int64(len(before))
		for index, start := range state.find.matches {
			end := state.find.engine.Ends[index]
			exp := expandFindRegexReplacement(regexMatcher, before[start:end], normalized)
			expandedList = append(expandedList, exp)
			projected += int64(len(exp) - (end - start))
		}
		if projected < 0 || projected > workspace.MaxDocumentSize || !current.FitsSavedSize(int(projected)) {
			state.message = fmt.Sprintf(state.local("替换结果超过 %d MiB，已取消", "Replacement exceeds %d MiB and was canceled"), workspace.MaxDocumentSize>>20)
			return
		}
		result.Grow(int(projected))
		previous := 0
		for index, start := range state.find.matches {
			result.WriteString(before[previous:start])
			result.WriteString(expandedList[index])
			previous = state.find.engine.Ends[index]
		}
		result.WriteString(before[previous:])
		if result.String() == before {
			return
		}
		current.Editor.ReplaceRange(text.Range{Start: 0, End: current.Editor.RuneCount()}, result.String())
	} else {
		index := state.find.index
		start, end := state.find.matches[index], state.find.engine.Ends[index]
		normalized := expandFindRegexReplacement(regexMatcher, before[start:end], normalizeDocumentNewlines(replacement, current.Newline()))
		if !current.FitsSavedSize(len(before) - (end - start) + len(normalized)) {
			state.message = fmt.Sprintf(state.local("替换结果超过 %d MiB，已取消", "Replacement exceeds %d MiB and was canceled"), workspace.MaxDocumentSize>>20)
			return
		}
		if err := current.EditRange(start, end, normalized); err != nil {
			state.message = err.Error()
			return
		}
	}
	if current.Kind == workspace.MarkdownKind {
		state.rich = renderedEditor{}
		state.table = tableEditor{}
		state.codeBlock = codeBlockEditor{}
		state.selection = renderedSelection{}
		state.parseEditableMarkdown(current.Text())
	}
	syncDocumentFind(state)
	if !all && len(state.find.matches) > 0 {
		state.find.index = min(prevIndex, len(state.find.matches)-1)
		selectDocumentMatch(state)
	}
}

func normalizeDocumentNewlines(value, newline string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if newline == "\r\n" {
		normalized = strings.ReplaceAll(normalized, "\n", "\r\n")
	}
	return normalized
}

func selectDocumentMatch(state *model) {
	if len(state.find.matches) == 0 {
		state.find.engine.PositionDeferred = false
		return
	}
	if state.pendingCompositionFocus() != (gfx.ID{}) {
		// Marked text owns the keyboard: scrolling a match into view would also
		// scroll the composing editor away and drop the focus it still owns.
		state.find.engine.PositionDeferred = true
		return
	}
	state.find.engine.PositionDeferred = false
	if current := state.session.Current(); current != nil && current.Kind == workspace.MarkdownKind {
		at := state.find.matches[state.find.index]
		if expandSectionRange(state, at, at) && state.mode != editMode {
			state.viewport.PendingAnchor = at
		}
	}
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.find.mode != editMode && state.mode == state.find.mode {
		match := state.find.visual[state.find.index]
		if match.block < len(state.html.blockY) && state.html.rect.Height > 0 {
			top := state.html.blockY[match.block]
			if top-state.html.scroll < 42 || top-state.html.scroll > state.html.rect.Height-60 {
				state.html.scroll = max(0, min(top-80, max(0, state.html.height-state.html.rect.Height)))
			}
		}
		return
	}
	if (state.find.mode == renderedMode || state.find.mode == readMode) && state.mode == state.find.mode && len(state.find.visual) > 0 {
		match := state.find.visual[state.find.index]
		if match.block < 0 {
			state.revealSourceLocation(state.find.matches[state.find.index], state.find.engine.Ends[state.find.index], state.local("已展开匹配位置的原文", "Expanded source at the match"))
		} else {
			state.sourceLocation.clearIfClean(&state.sourceLocation)
		}
		if match.block >= 0 && match.block < len(state.preview.blocks) && state.previewRect.Height > 0 {
			top := renderedFindMatchTop(state.preview.blocks, match)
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
	start := state.find.matches[state.find.index]
	end := start + len(state.find.engine.Query)
	if state.find.index < len(state.find.engine.Ends) {
		end = state.find.engine.Ends[state.find.index]
	}
	current.Editor.SetSelection(text.Range{
		Start: utf8.RuneCountInString(source[:start]), End: utf8.RuneCountInString(source[:end]),
	})
}

func renderedFindMatchTop(blocks []previewBlock, match renderedMatch) float32 {
	block := &blocks[match.block]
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

func paintDocumentFind(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	state.find.rect = ui.Rect{}
	if !state.find.open || bounds.Width < 180 {
		return
	}
	replaceable := documentReplaceAvailable(state.mode, state.session.Current())
	width := min(float32(448), bounds.Width-24)
	height := float32(44)
	if replaceable {
		height = 80
	}
	bar := ui.Rect{X: bounds.X + bounds.Width - width - 14, Y: bounds.Y + 8, Width: width, Height: height}
	state.find.rect = bar
	canvas.PushLayer(layerFindBar)
	defer canvas.PopLayer()
	paintPopoverSurface(canvas, palette, bar)
	controlsWidth := float32(236)
	wordCaption, scopeCaption := state.local("词", "W"), state.local("选区", "Sel")
	wordWidth := max(float32(24), canvas.TextWidthWeight(wordCaption, palette.textSize(12), gfx.WeightMedium)+12)
	scopeWidth := max(float32(24), canvas.TextWidthWeight(scopeCaption, palette.textSize(12), gfx.WeightMedium)+12)
	controlsWidth += wordWidth - 24 + scopeWidth - 24
	if replaceable {
		controlsWidth = 212 + wordWidth - 24
	}
	field := ui.Rect{X: bar.X + 8, Y: bar.Y + 8, Width: max(28, bar.Width-controlsWidth), Height: 28}
	side := state.session.Current() != nil && state.session.Current().Kind == workspace.MarkdownKind && field.Width >= 86
	if side {
		field.Width -= 26
	}
	findTheme := theme
	findTheme.Metrics.FontSizeM = palette.textSize(12)
	if state.find.err != "" {
		findTheme.Input = palette.danger
	}
	query := state.find.input.Editor.String()
	focused := canvas.Focused() == findInputID
	components.PaintInput(canvas, findTheme, field, components.InputSnapshot{
		ID: findInputID, Label: state.local("文内查找", "Find in document"), Value: query, Placeholder: state.local("查找当前文档…", "Find in document…"),
		Focused: focused, PlatformEditing: focused && query != "", ShowCaret: focused && query == "",
	})
	count := "0/0"
	if len(state.find.matches) > 0 {
		count = strconv.Itoa(state.find.index+1) + "/" + strconv.Itoa(len(state.find.matches))
	}
	canvas.LabelCenter(count, ui.Rect{X: field.X + field.Width + 4, Y: bar.Y + 8, Width: 40, Height: 28}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
	x := field.X + field.Width + 46
	fieldsReady := state.find.compositionFocus().IsZero()
	if side {
		paintSideAction(canvas, palette, refPaneFindMatchID, ui.Rect{X: x, Y: bar.Y + 8, Width: 22, Height: 28}, state.local("在旁边打开匹配项", "Open match to the side")+" · "+besideKeyLabel(), fieldsReady && len(state.find.matches) > 0, func() { state.referenceFindMatch() })
		x += 26
	}
	step := func(direction int) {
		if focus, moved := state.find.step(direction); !focus.IsZero() {
			state.focusRequest = focus
		} else if moved {
			selectDocumentMatch(state)
		}
	}
	findCommand(canvas, findPreviousID, "↑", state.local("上一个匹配", "Previous match"), ui.Rect{X: x, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() { step(-1) })
	findCommand(canvas, findNextID, "↓", state.local("下一个匹配", "Next match"), ui.Rect{X: x + 26, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() { step(1) })
	flagsEnabled := state.pendingCompositionFocus().IsZero() && fieldsReady
	findCommand(canvas, findCaseID, "Aa", state.local("区分大小写", "Match case"), ui.Rect{X: x + 52, Y: bar.Y + 9, Width: 24, Height: 26}, state.find.caseSensitive, flagsEnabled, palette, func() { state.find.caseSensitive = !state.find.caseSensitive })
	findCommand(canvas, findRegexID, ".*", state.local("正则表达式", "Regular expression"), ui.Rect{X: x + 78, Y: bar.Y + 9, Width: 24, Height: 26}, state.find.regex, flagsEnabled, palette, func() { state.find.regex = !state.find.regex })
	findCommand(canvas, findWholeWordID, wordCaption, state.local("整词匹配", "Match whole words"), ui.Rect{X: x + 104, Y: bar.Y + 9, Width: wordWidth, Height: 26}, state.find.engine.WholeWord, flagsEnabled, palette, func() { state.find.engine.WholeWord = !state.find.engine.WholeWord })
	if replaceable {
		findCommand(canvas, findCloseID, "×", state.local("关闭查找", "Close find"), ui.Rect{X: x + 106 + wordWidth, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() {
			state.focusRequest = closeDocumentFind(state)
		})
		scopeWidth = max(36, scopeWidth)
		replaceField := ui.Rect{X: bar.X + 8, Y: bar.Y + 44, Width: bar.Width - 166 - (scopeWidth - 36), Height: 28}
		focused := canvas.Focused() == replaceInputID
		components.PaintInput(canvas, findTheme, replaceField, components.InputSnapshot{
			ID: replaceInputID, Label: state.local("替换文本", "Replacement text"), Value: state.find.replaceInput.Editor.String(), Placeholder: state.local("替换为…", "Replace with…"),
			Focused: focused, PlatformEditing: focused && state.find.replaceInput.Editor.String() != "", ShowCaret: focused && state.find.replaceInput.Editor.String() == "",
		})
		left := replaceField.X + replaceField.Width + 6
		findCommand(canvas, findScopeID, scopeCaption, state.local("仅在选区中查找", "Find in selection only"), ui.Rect{X: left, Y: bar.Y + 45, Width: scopeWidth, Height: 26}, state.find.selectedOnly, flagsEnabled && (state.find.engine.ScopeValid || state.find.selectedOnly), palette, func() {
			state.find.selectedOnly = !state.find.selectedOnly
		})
		findCommand(canvas, replaceOneID, state.local("替换", "Replace"), state.local("替换当前匹配", "Replace current match"), ui.Rect{X: left + scopeWidth + 2, Y: bar.Y + 45, Width: 52, Height: 26}, false, flagsEnabled && len(state.find.matches) > 0 && state.find.err == "", palette, func() { replaceDocumentMatches(state, false) })
		findCommand(canvas, replaceAllID, state.local("全部", "All"), state.local("替换所有匹配", "Replace all matches"), ui.Rect{X: left + scopeWidth + 56, Y: bar.Y + 45, Width: 52, Height: 26}, false, flagsEnabled && len(state.find.matches) > 0 && state.find.err == "", palette, func() { replaceDocumentMatches(state, true) })
	} else {
		findCommand(canvas, findScopeID, scopeCaption, state.local("仅在选区中查找", "Find in selection only"), ui.Rect{X: x + 106 + wordWidth, Y: bar.Y + 9, Width: scopeWidth, Height: 26}, state.find.selectedOnly, flagsEnabled && (state.find.engine.ScopeValid || state.find.selectedOnly), palette, func() { state.find.selectedOnly = !state.find.selectedOnly })
		findCommand(canvas, findCloseID, "×", state.local("关闭查找", "Close find"), ui.Rect{X: x + 108 + wordWidth + scopeWidth, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() {
			state.focusRequest = closeDocumentFind(state)
		})
	}
}
