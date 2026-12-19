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
	"markstack/internal/richedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const maxDocumentMatches = 10000

var findWholeWordID = controlTree.ID(page, "find-whole-word")

type renderedMatch struct {
	block      int
	start, end int
	cell       int
	cellStart  int
}

func (find *findController) compositionFocus() gfx.ID {
	if _, composing := find.editor.Composition(); composing {
		return findInputID
	}
	if _, composing := find.replaceEditor.Composition(); composing {
		return replaceInputID
	}
	return gfx.ID{}
}

func openDocumentFind(state *model) {
	if current := state.session.Current(); current != nil {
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
			if sel, ok := state.markdownCommandSelection(app.TextEvent{}); ok && sel.Anchor != sel.Head {
				a, b := sel.Range()
				state.find.scope = text.Span{Start: a, End: b}
			} else {
				state.find.scope = text.Span{}
			}
		case current.Kind == workspace.MarkdownKind && state.mode == readMode && !state.readingSelection.Empty() && state.readingSelectionValid():
			selection := state.readingHighlight()
			blocks := state.preview.sourceBlocks
			a, b, prefix, suffix, ok := renderedSelectionSourceRange([]byte(current.Text()), blocks, renderedMapping(&state.parsed, blocks), selection.first, selection.last, selection.firstOffset, selection.lastOffset)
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
		state.find.scopeValid = state.find.scope.Start < state.find.scope.End
		state.find.scopeDocument = current.ID
		state.find.source = current.Editor.CommittedString()
	}
	state.find.open = true
	state.find.document = 0
	state.chrome.headingMenuOpen = false
	state.focusRequest = findInputID
}

func sourceIndentAvailable(state *model) bool {
	current := state.session.Current()
	return current != nil && !current.ReadOnly() && state.mode == editMode && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind)
}

func sourceRegexReplaceAvailable(state *model) bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		return false
	}
	if state.mode == editMode && (current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		return true
	}
	return current.Kind == workspace.MarkdownKind && (state.mode == editMode || state.mode == splitMode)
}

func renderedMarkdownReplaceAvailable(state *model) bool {
	current := state.session.Current()
	return current != nil && !current.ReadOnly() && state.mode == renderedMode && current.Kind == workspace.MarkdownKind
}

func documentReplaceAvailable(state *model) bool {
	return sourceRegexReplaceAvailable(state) || renderedMarkdownReplaceAvailable(state)
}

func syncDocumentFind(state *model) {
	if !state.find.open {
		return
	}
	current := state.session.Current()
	if current == nil {
		return
	}
	query, source := state.find.editor.CommittedString(), current.Editor.CommittedString()
	if state.find.scopeDocument != current.ID {
		state.find.scopeValid = false
	} else if state.find.scopeValid && state.find.source != source {
		state.find.scope, state.find.scopeValid = reconcileFindScope(state.find.source, source, state.find.scope)
	}
	if state.find.deferred && state.pendingCompositionFocus() == (gfx.ID{}) {
		// The last answer skipped source-backed results because composition owned
		// the keyboard. With composition finished, answer the query fully.
		state.find.deferred = false
		state.find.document = 0
	}
	if state.find.document == current.ID && state.find.query == query && state.find.source == source && state.find.mode == state.mode &&
		state.find.appliedRegex == state.find.regex && state.find.appliedCase == state.find.caseSensitive && state.find.appliedScope == state.find.selectedOnly && state.find.appliedWord == state.find.wholeWord {
		if state.find.positionDeferred {
			selectDocumentMatch(state)
		}
		return
	}
	state.find.document, state.find.query, state.find.source = current.ID, query, source
	state.find.appliedRegex, state.find.appliedCase, state.find.appliedScope = state.find.regex, state.find.caseSensitive, state.find.selectedOnly
	state.find.appliedWord = state.find.wholeWord
	state.find.index = 0
	state.find.matches = state.find.matches[:0]
	state.find.ends = state.find.ends[:0]
	state.find.visual = state.find.visual[:0]
	state.sourceLocation.clearIfClean(&state.sourceLocation)
	if state.find.err != "" && state.message == state.find.err {
		state.message = ""
	}
	state.find.err = ""
	state.find.deferred = false
	state.find.positionDeferred = false
	if state.find.selectedOnly && !state.find.scopeValid {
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
	if sourceRegexReplaceAvailable(state) {
		indices, ok := findRanges(source)
		if !ok {
			return
		}
		for _, pair := range indices {
			if pair[0] == pair[1] || state.find.selectedOnly && (pair[0] < state.find.scope.Start || pair[1] > state.find.scope.End) {
				continue
			}
			state.find.matches = append(state.find.matches, pair[0])
			state.find.ends = append(state.find.ends, pair[1])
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
				if !appendVisualFindMatch(state, renderedMatch{block: index, start: pair[0], end: pair[1]}) {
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
				state.find.deferred = true
				state.find.matches = nil
				state.find.ends = nil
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
		state.find.ends = append(state.find.ends, pair[1])
	}
	selectDocumentMatch(state)
}

func rejectExcessiveFindMatches(state *model) {
	state.find.matches = state.find.matches[:0]
	state.find.ends = state.find.ends[:0]
	state.find.visual = state.find.visual[:0]
	state.find.err = state.local("匹配过多，请缩小搜索范围", "Too many matches; narrow the search scope")
	state.message = state.find.err
	state.find.mode = state.mode
}

func appendVisualFindMatch(state *model, match renderedMatch) bool {
	if len(state.find.matches) >= maxDocumentMatches {
		rejectExcessiveFindMatches(state)
		return false
	}
	state.find.matches = append(state.find.matches, len(state.find.matches))
	state.find.visual = append(state.find.visual, match)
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
		if state.focusMarkdownInlineSource(state.find.matches[index], state.find.ends[index]) {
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
	if !state.regex || state.query == "" {
		return nil
	}
	pattern := state.query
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

func stepDocumentFind(state *model, direction int) {
	if focus := state.find.compositionFocus(); !focus.IsZero() {
		state.focusRequest = focus
		return
	}
	if len(state.find.matches) == 0 {
		return
	}
	state.find.index = (state.find.index + direction + len(state.find.matches)) % len(state.find.matches)
	selectDocumentMatch(state)
}

func replaceDocumentMatches(state *model, all bool) {
	if !state.find.open || !documentReplaceAvailable(state) {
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
	if state.find.err != "" || len(state.find.matches) == 0 || state.find.document != current.ID || state.find.source != current.Text() {
		return
	}
	before := current.Text()
	replacement := state.find.replaceEditor.CommittedString()
	if strings.IndexByte(replacement, 0) >= 0 {
		state.message = state.local("替换文本包含 NUL 字节，已取消", "Replacement text contains a NUL byte; canceled")
		return
	}
	prevIndex := state.find.index
	if renderedMarkdownReplaceAvailable(state) {
		replaceRenderedMarkdownMatches(state, current, before, replacement, all)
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
			end := state.find.ends[index]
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
			previous = state.find.ends[index]
		}
		result.WriteString(before[previous:])
		if result.String() == before {
			return
		}
		current.Editor.ReplaceRange(text.Range{Start: 0, End: current.Editor.RuneCount()}, result.String())
	} else {
		index := state.find.index
		start, end := state.find.matches[index], state.find.ends[index]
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

func replaceRenderedMarkdownMatch(state *model, buf []byte, start, end int, visual renderedMatch, replacement, newline string) ([]byte, bool, string) {
	if start < 0 || end < start || end > len(buf) {
		return nil, false, state.local("替换区间无效", "Invalid replacement range")
	}
	if visual.block >= 0 && visual.block < len(state.parsed.Blocks) {
		block := state.parsed.Blocks[visual.block]
		switch block.Kind {
		case markdown.Table:
			if strings.ContainsAny(replacement, "\r\n|") {
				return nil, false, state.local("表格单元格替换不能包含换行或未转义的 |", "Table cell replacements cannot contain line breaks or unescaped |")
			}
		case markdown.Code:
		default:
			if strings.ContainsAny(replacement, "\r\n") {
				return nil, false, state.local("排版态替换暂不支持插入换行", "Rendered replacements do not support inserting line breaks")
			}
			r := command.InsertText(buf, editing.TextSelection(start, end), replacement, newline)
			if r.Err == nil {
				if len(r.Patches) == 0 {
					return buf, true, ""
				}
				return command.Apply(buf, r.Patches), true, ""
			}
			return nil, false, state.commandErrorText(r.Err)
		}
	}
	out := make([]byte, 0, len(buf)-(end-start)+len(replacement))
	out = append(out, buf[:start]...)
	out = append(out, replacement...)
	out = append(out, buf[end:]...)
	return out, true, ""
}

func replaceRenderedMarkdownMatches(state *model, current *session.Document, before, replacement string, all bool) {
	newline := current.Newline()
	normalized := normalizeDocumentNewlines(replacement, newline)
	if !all {
		index := state.find.index
		if index < 0 || index >= len(state.find.matches) || index >= len(state.find.ends) {
			return
		}
		start, end := state.find.matches[index], state.find.ends[index]
		visual := renderedMatch{block: -1}
		normalized = expandFindRegexReplacement(state.find.compileActiveFindRegex(), before[start:end], normalized)
		if index < len(state.find.visual) {
			visual = state.find.visual[index]
		}
		next, ok, reason := replaceRenderedMarkdownMatch(state, []byte(before), start, end, visual, normalized, newline)
		if !ok {
			state.message = reason
			return
		}
		if string(next) == before {
			return
		}
		if !current.FitsSavedSize(len(next)) {
			state.message = fmt.Sprintf(state.local("替换结果超过 %d MiB，已取消", "Replacement exceeds %d MiB and was canceled"), workspace.MaxDocumentSize>>20)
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
		state.message = ""
	} else {
		type spanItem struct {
			start, end int
			visual     renderedMatch
		}
		var items []spanItem
		lastEnd := 0
		for i, start := range state.find.matches {
			if i >= len(state.find.ends) {
				break
			}
			end := state.find.ends[i]
			if start < lastEnd || end <= start {
				continue
			}
			visual := renderedMatch{block: -1}
			if i < len(state.find.visual) {
				visual = state.find.visual[i]
			}
			items = append(items, spanItem{start: start, end: end, visual: visual})
			lastEnd = end
		}
		buf := []byte(before)
		replaced, skipped := 0, 0
		for i := len(items) - 1; i >= 0; i-- {
			item := items[i]
			exp := expandFindRegexReplacement(state.find.compileActiveFindRegex(), string(buf[item.start:item.end]), normalized)
			nextBuf, ok, _ := replaceRenderedMarkdownMatch(state, buf, item.start, item.end, item.visual, exp, newline)
			if !ok {
				skipped++
				continue
			}
			buf = nextBuf
			replaced++
		}
		if replaced == 0 || string(buf) == before {
			if skipped > 0 {
				state.message = state.local("无可安全替换的匹配（已跳过只读或表格边界匹配）", "No matches can be replaced safely (read-only or table-boundary matches were skipped)")
			}
			return
		}
		if !current.FitsSavedSize(len(buf)) {
			state.message = fmt.Sprintf(state.local("替换结果超过 %d MiB，已取消", "Replacement exceeds %d MiB and was canceled"), workspace.MaxDocumentSize>>20)
			return
		}
		current.Editor.ReplaceRange(text.Range{Start: 0, End: current.Editor.RuneCount()}, string(buf))
		if skipped > 0 {
			state.message = fmt.Sprintf(state.local("已替换 %d 处（跳过 %d 处不安全匹配）", "Replaced %d matches (skipped %d unsafe matches)"), replaced, skipped)
		} else {
			state.message = ""
		}
	}
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.selection = renderedSelection{}
	state.parseEditableMarkdown(current.Text())
	syncDocumentFind(state)
}

func selectDocumentMatch(state *model) {
	if len(state.find.matches) == 0 {
		state.find.positionDeferred = false
		return
	}
	if state.pendingCompositionFocus() != (gfx.ID{}) {
		// Marked text owns the keyboard: scrolling a match into view would also
		// scroll the composing editor away and drop the focus it still owns.
		state.find.positionDeferred = true
		return
	}
	state.find.positionDeferred = false
	if current := state.session.Current(); current != nil && current.Kind == workspace.MarkdownKind {
		at := state.find.matches[state.find.index]
		if expandSectionRange(state, at, at) && state.mode != editMode {
			state.pendingAnchor = at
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
			state.revealSourceLocation(state.find.matches[state.find.index], state.find.ends[state.find.index], state.local("已展开匹配位置的原文", "Expanded source at the match"))
		} else {
			state.sourceLocation.clearIfClean(&state.sourceLocation)
		}
		if match.block >= 0 && match.block < len(state.preview.blocks) && state.previewRect.Height > 0 {
			top := renderedFindMatchTop(state, match)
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
	end := start + len(state.find.query)
	if state.find.index < len(state.find.ends) {
		end = state.find.ends[state.find.index]
	}
	current.Editor.SetSelection(text.Range{
		Start: utf8.RuneCountInString(source[:start]), End: utf8.RuneCountInString(source[:end]),
	})
}

func renderedFindMatchTop(state *model, match renderedMatch) float32 {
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

func paintDocumentFind(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	state.find.rect = ui.Rect{}
	if !state.find.open || bounds.Width < 180 {
		return
	}
	replaceable := documentReplaceAvailable(state)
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
	field := ui.Rect{X: bar.X + 8, Y: bar.Y + 8, Width: bar.Width - controlsWidth, Height: 28}
	findTheme := theme
	findTheme.Metrics.FontSizeM = palette.textSize(12)
	if state.find.err != "" {
		findTheme.Input = palette.danger
	}
	query := state.find.editor.String()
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
	findCommand(canvas, findPreviousID, "↑", state.local("上一个匹配", "Previous match"), ui.Rect{X: x, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() { stepDocumentFind(state, -1) })
	findCommand(canvas, findNextID, "↓", state.local("下一个匹配", "Next match"), ui.Rect{X: x + 26, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() { stepDocumentFind(state, 1) })
	flagsEnabled := state.pendingCompositionFocus().IsZero() && fieldsReady
	findCommand(canvas, findCaseID, "Aa", state.local("区分大小写", "Match case"), ui.Rect{X: x + 52, Y: bar.Y + 9, Width: 24, Height: 26}, state.find.caseSensitive, flagsEnabled, palette, func() { state.find.caseSensitive = !state.find.caseSensitive })
	findCommand(canvas, findRegexID, ".*", state.local("正则表达式", "Regular expression"), ui.Rect{X: x + 78, Y: bar.Y + 9, Width: 24, Height: 26}, state.find.regex, flagsEnabled, palette, func() { state.find.regex = !state.find.regex })
	findCommand(canvas, findWholeWordID, wordCaption, state.local("整词匹配", "Match whole words"), ui.Rect{X: x + 104, Y: bar.Y + 9, Width: wordWidth, Height: 26}, state.find.wholeWord, flagsEnabled, palette, func() { state.find.wholeWord = !state.find.wholeWord })
	if replaceable {
		findCommand(canvas, findCloseID, "×", state.local("关闭查找", "Close find"), ui.Rect{X: x + 106 + wordWidth, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() {
			state.focusRequest = closeDocumentFind(state)
		})
		scopeWidth = max(36, scopeWidth)
		replaceField := ui.Rect{X: bar.X + 8, Y: bar.Y + 44, Width: bar.Width - 166 - (scopeWidth - 36), Height: 28}
		focused := canvas.Focused() == replaceInputID
		components.PaintInput(canvas, findTheme, replaceField, components.InputSnapshot{
			ID: replaceInputID, Label: state.local("替换文本", "Replacement text"), Value: state.find.replaceEditor.String(), Placeholder: state.local("替换为…", "Replace with…"),
			Focused: focused, PlatformEditing: focused && state.find.replaceEditor.String() != "", ShowCaret: focused && state.find.replaceEditor.String() == "",
		})
		left := replaceField.X + replaceField.Width + 6
		findCommand(canvas, findScopeID, scopeCaption, state.local("仅在选区中查找", "Find in selection only"), ui.Rect{X: left, Y: bar.Y + 45, Width: scopeWidth, Height: 26}, state.find.selectedOnly, flagsEnabled && (state.find.scopeValid || state.find.selectedOnly), palette, func() {
			state.find.selectedOnly = !state.find.selectedOnly
		})
		findCommand(canvas, replaceOneID, state.local("替换", "Replace"), state.local("替换当前匹配", "Replace current match"), ui.Rect{X: left + scopeWidth + 2, Y: bar.Y + 45, Width: 52, Height: 26}, false, flagsEnabled && len(state.find.matches) > 0 && state.find.err == "", palette, func() { replaceDocumentMatches(state, false) })
		findCommand(canvas, replaceAllID, state.local("全部", "All"), state.local("替换所有匹配", "Replace all matches"), ui.Rect{X: left + scopeWidth + 56, Y: bar.Y + 45, Width: 52, Height: 26}, false, flagsEnabled && len(state.find.matches) > 0 && state.find.err == "", palette, func() { replaceDocumentMatches(state, true) })
	} else {
		findCommand(canvas, findScopeID, scopeCaption, state.local("仅在选区中查找", "Find in selection only"), ui.Rect{X: x + 106 + wordWidth, Y: bar.Y + 9, Width: scopeWidth, Height: 26}, state.find.selectedOnly, flagsEnabled && (state.find.scopeValid || state.find.selectedOnly), palette, func() { state.find.selectedOnly = !state.find.selectedOnly })
		findCommand(canvas, findCloseID, "×", state.local("关闭查找", "Close find"), ui.Rect{X: x + 108 + wordWidth + scopeWidth, Y: bar.Y + 9, Width: 24, Height: 26}, false, fieldsReady, palette, func() {
			state.focusRequest = closeDocumentFind(state)
		})
	}
}
