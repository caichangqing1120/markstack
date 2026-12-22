package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/internal/docfind"
	"markstack/internal/editing"
	"markstack/internal/i18n"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	errRenderedTableReplacement   = errors.New("rendered table replacement contains a newline or unescaped |")
	errRenderedReplacementNewline = errors.New("rendered replacement cannot insert line breaks")
)

func replaceRenderedMarkdownMatch(buf []byte, blockKind markdown.Kind, hasBlock bool, start, end int, replacement, newline string) ([]byte, error) {
	if start < 0 || end < start || end > len(buf) {
		return nil, docfind.ErrInvalidRange
	}
	if hasBlock {
		switch blockKind {
		case markdown.Table:
			if strings.ContainsAny(replacement, "\r\n|") {
				return nil, errRenderedTableReplacement
			}
		case markdown.Code:
		default:
			if strings.ContainsAny(replacement, "\r\n") {
				return nil, errRenderedReplacementNewline
			}
			r := command.InsertText(buf, editing.TextSelection(start, end), replacement, newline)
			if r.Err != nil {
				return nil, r.Err
			}
			if len(r.Patches) == 0 {
				return buf, nil
			}
			return command.Apply(buf, r.Patches), nil
		}
	}
	out := make([]byte, 0, len(buf)-(end-start)+len(replacement))
	out = append(out, buf[:start]...)
	out = append(out, replacement...)
	out = append(out, buf[end:]...)
	return out, nil
}

func renderedReplaceReason(err error, locale i18n.Locale) string {
	switch {
	case errors.Is(err, docfind.ErrInvalidRange):
		return i18n.Legacy(locale, "替换区间无效", "Invalid replacement range")
	case errors.Is(err, errRenderedTableReplacement):
		return i18n.Legacy(locale, "表格单元格替换不能包含换行或未转义的 |", "Table cell replacements cannot contain line breaks or unescaped |")
	case errors.Is(err, errRenderedReplacementNewline):
		return i18n.Legacy(locale, "排版态替换暂不支持插入换行", "Rendered replacements do not support inserting line breaks")
	default:
		return command.ErrorText(locale, err)
	}
}

func (find *findController) replaceRenderedMarkdownMatches(
	current *session.Document,
	blocks []markdown.Block,
	before, replacement string,
	all bool,
	locale i18n.Locale,
) (message string, changed bool) {
	newline := current.Newline()
	normalized := normalizeDocumentNewlines(replacement, newline)
	blockAt := func(visual renderedMatch) (markdown.Kind, bool) {
		if visual.block < 0 || visual.block >= len(blocks) {
			return 0, false
		}
		return blocks[visual.block].Kind, true
	}
	if !all {
		index := find.index
		if index < 0 || index >= len(find.matches) || index >= len(find.engine.Ends) {
			return "", false
		}
		start, end := find.matches[index], find.engine.Ends[index]
		visual := renderedMatch{block: -1}
		normalized = expandFindRegexReplacement(find.compileActiveFindRegex(), before[start:end], normalized)
		if index < len(find.visual) {
			visual = find.visual[index]
		}
		kind, hasBlock := blockAt(visual)
		next, err := replaceRenderedMarkdownMatch([]byte(before), kind, hasBlock, start, end, normalized, newline)
		if err != nil {
			return renderedReplaceReason(err, locale), false
		}
		if string(next) == before {
			return "", false
		}
		if !current.FitsSavedSize(len(next)) {
			return fmt.Sprintf(i18n.Legacy(locale, "替换结果超过 %d MiB，已取消", "Replacement exceeds %d MiB and was canceled"), workspace.MaxDocumentSize>>20), false
		}
		patches := command.Diff([]byte(before), next)
		if len(patches) == 0 {
			return "", false
		}
		docPatches := make([]session.Patch, len(patches))
		for i, p := range patches {
			docPatches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
		}
		beforeSel := runeSelection([]byte(before), editing.TextSelection(start, end))
		afterCaret := utf8.RuneCount(next[:min(len(next), start+len(normalized))])
		if err := current.ApplyPatches(docPatches, beforeSel, text.Range{Start: afterCaret, End: afterCaret}); err != nil {
			return err.Error(), false
		}
		return "", true
	}
	type spanItem struct {
		start, end int
		visual     renderedMatch
	}
	var items []spanItem
	lastEnd := 0
	for i, start := range find.matches {
		if i >= len(find.engine.Ends) {
			break
		}
		end := find.engine.Ends[i]
		if start < lastEnd || end <= start {
			continue
		}
		visual := renderedMatch{block: -1}
		if i < len(find.visual) {
			visual = find.visual[i]
		}
		items = append(items, spanItem{start: start, end: end, visual: visual})
		lastEnd = end
	}
	buf := []byte(before)
	replaced, skipped := 0, 0
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		exp := expandFindRegexReplacement(find.compileActiveFindRegex(), string(buf[item.start:item.end]), normalized)
		kind, hasBlock := blockAt(item.visual)
		nextBuf, err := replaceRenderedMarkdownMatch(buf, kind, hasBlock, item.start, item.end, exp, newline)
		if err != nil {
			skipped++
			continue
		}
		buf = nextBuf
		replaced++
	}
	if replaced == 0 || string(buf) == before {
		if skipped > 0 {
			return i18n.Legacy(locale, "无可安全替换的匹配（已跳过只读或表格边界匹配）", "No matches can be replaced safely (read-only or table-boundary matches were skipped)"), false
		}
		return "", false
	}
	if !current.FitsSavedSize(len(buf)) {
		return fmt.Sprintf(i18n.Legacy(locale, "替换结果超过 %d MiB，已取消", "Replacement exceeds %d MiB and was canceled"), workspace.MaxDocumentSize>>20), false
	}
	current.Editor.ReplaceRange(text.Range{Start: 0, End: current.Editor.RuneCount()}, string(buf))
	if skipped > 0 {
		return fmt.Sprintf(i18n.Legacy(locale, "已替换 %d 处（跳过 %d 处不安全匹配）", "Replaced %d matches (skipped %d unsafe matches)"), replaced, skipped), true
	}
	return "", true
}
