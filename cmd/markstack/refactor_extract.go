package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

type extractedSectionRange struct {
	startByte int
	endByte   int
	title     string
	body      string
}

func findSectionRangeAtByte(src string, caretByte int) (extractedSectionRange, bool) {
	if src == "" {
		return extractedSectionRange{}, false
	}
	if caretByte < 0 {
		caretByte = 0
	}
	if caretByte > len(src) {
		caretByte = len(src)
	}
	type headingPos struct {
		start int
		level int
		title string
	}
	var headings []headingPos
	inFence := false
	lineStart := 0
	for lineStart <= len(src) {
		nl := strings.IndexByte(src[lineStart:], '\n')
		lineEnd := len(src)
		if nl >= 0 {
			lineEnd = lineStart + nl
		}
		line := strings.TrimSuffix(src[lineStart:lineEnd], "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		} else if !inFence && strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for lvl < len(trimmed) && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl >= 1 && lvl <= 6 && lvl < len(trimmed) && trimmed[lvl] == ' ' {
				title := strings.TrimSpace(trimmed[lvl+1:])
				if title != "" {
					headings = append(headings, headingPos{start: lineStart, level: lvl, title: title})
				}
			}
		}
		if nl < 0 {
			break
		}
		lineStart = lineEnd + 1
	}
	if len(headings) == 0 {
		return extractedSectionRange{}, false
	}

	activeIdx := 0
	for i, h := range headings {
		if h.start <= caretByte {
			activeIdx = i
		} else {
			break
		}
	}
	target := headings[activeIdx]
	endByte := len(src)
	for i := activeIdx + 1; i < len(headings); i++ {
		if headings[i].level <= target.level {
			endByte = headings[i].start
			break
		}
	}
	return extractedSectionRange{
		startByte: target.start,
		endByte:   endByte,
		title:     target.title,
		body:      src[target.start:endByte],
	}, true
}

func sanitizeNoteFileStem(title string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.TrimSpace(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	stem := strings.Trim(b.String(), "-_")
	if stem == "" {
		return "extracted-note"
	}
	return stem
}

func (state *model) activeDocumentCaretByte() int {
	cur := state.session.Current()
	if cur == nil {
		return 0
	}
	src := cur.Text()
	if state.mode == renderedMode && state.rich.active && state.rich.documentID == cur.ID &&
		state.rich.index >= 0 && state.rich.index < len(state.parsed.Blocks) {
		return state.parsed.Blocks[state.rich.index].Start
	}
	return byteOffsetOfRune(src, cur.Editor.Caret())
}

func (state *model) extractCurrentSectionToNote() {
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() {
		msg := state.local("当前文档不支持章节拆分", "Active document does not support section extraction")
		state.message = msg
		return
	}
	if state.session.Root == "" || cur.Path == "" {
		msg := state.local("请先将文档保存到工作区后再拆分章节", "Save note inside a workspace folder before extracting sections")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	if !state.flushCardDraft() {
		return
	}
	src := cur.Text()
	sec, ok := findSectionRangeAtByte(src, state.activeDocumentCaretByte())
	if !ok {
		msg := state.local("未检测到可拆分的 Markdown 标题章节", "No Markdown heading section found at cursor")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	dir := filepath.Dir(cur.Path)
	baseStem := sanitizeNoteFileStem(sec.title)
	newline := cur.Newline()
	noteBody := editorcore.NormalizeMarkdownNewlines(strings.TrimSpace(sec.body)+"\n", newline)
	var noteBytes []byte
	if cur.HasBOM() {
		noteBytes = make([]byte, 0, 3+len(noteBody))
		noteBytes = append(noteBytes, 0xef, 0xbb, 0xbf)
		noteBytes = append(noteBytes, noteBody...)
	} else {
		noteBytes = []byte(noteBody)
	}
	stem, err := createUniqueExtractedNote(state.session.Root, dir, baseStem, noteBytes)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, workspace.ErrConflict) {
			msg = state.local("同名拆分文件过多，请先整理目标目录或修改标题", "Too many duplicate extracted note names; rename heading or clean target folder")
		}
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	var linkMarkup string
	if state.preferences.WikiLinkStyle == "wikilink" {
		if stem != sec.title {
			linkMarkup = fmt.Sprintf("[[%s|%s]]", stem, sec.title)
		} else {
			linkMarkup = fmt.Sprintf("[[%s]]", stem)
		}
	} else {
		linkMarkup = fmt.Sprintf("[%s](%s.md)", sec.title, stem)
	}
	replacement := linkMarkup + newline + newline

	startRune := utf8.RuneCountInString(src[:sec.startByte])
	endRune := utf8.RuneCountInString(src[:sec.endByte])
	endCaret := startRune + utf8.RuneCountInString(replacement)
	patch := markdownedit.SourcePatch{Start: sec.startByte, End: sec.endByte, Text: replacement}
	if err := applyMarkdownPatch(cur, patch, text.Range{Start: startRune, End: endRune}, text.Range{Start: endCaret, End: endCaret}); err != nil {
		state.message = err.Error()
		return
	}

	state.refresh()
	state.resetDocumentView()
	state.refreshBacklinks()
	msg := fmt.Sprintf(state.local("已拆分章节至 %s.md", "Extracted section to %s.md"), stem)
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
}

const maxExtractedNoteSuffix = 9999

func createUniqueExtractedNote(root, dir, baseStem string, data []byte) (string, error) {
	relDir := ""
	useWorkspace := false
	if root != "" {
		if r, err := filepath.Rel(evalPathClean(root), evalPathClean(dir)); err == nil && (r == "." || filepath.IsLocal(r)) {
			relDir = r
			useWorkspace = true
		}
	}
	for suffix := 1; suffix <= maxExtractedNoteSuffix; suffix++ {
		stem := baseStem
		if suffix > 1 {
			stem = fmt.Sprintf("%s-%d", baseStem, suffix)
		}
		destPath := filepath.Join(dir, stem+".md")
		if _, err := os.Lstat(destPath); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if useWorkspace {
			relPath := stem + ".md"
			if relDir != "." && relDir != "" {
				relPath = filepath.Join(relDir, relPath)
			}
			_, err := workspace.CreateMarkdown(root, relPath, data)
			if errors.Is(err, workspace.ErrConflict) || errors.Is(err, os.ErrExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			return stem, nil
		}
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, wErr := f.Write(data); wErr != nil {
			_ = f.Close()
			_ = os.Remove(destPath)
			return "", wErr
		}
		if sErr := f.Sync(); sErr != nil {
			_ = f.Close()
			_ = os.Remove(destPath)
			return "", sErr
		}
		if cErr := f.Close(); cErr != nil {
			_ = os.Remove(destPath)
			return "", cErr
		}
		return stem, nil
	}
	return "", workspace.ErrConflict
}
