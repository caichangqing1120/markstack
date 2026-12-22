package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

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
	sec, ok := workspace.FindSectionRangeAtByte(src, state.activeDocumentCaretByte())
	if !ok {
		msg := state.local("未检测到可拆分的 Markdown 标题章节", "No Markdown heading section found at cursor")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	dir := filepath.Dir(cur.Path)
	baseStem := workspace.SanitizeNoteFileStem(sec.Title)
	newline := cur.Newline()
	noteBody := editorcore.NormalizeMarkdownNewlines(strings.TrimSpace(sec.Body)+"\n", newline)
	var noteBytes []byte
	if cur.HasBOM() {
		noteBytes = make([]byte, 0, 3+len(noteBody))
		noteBytes = append(noteBytes, 0xef, 0xbb, 0xbf)
		noteBytes = append(noteBytes, noteBody...)
	} else {
		noteBytes = []byte(noteBody)
	}
	stem, err := workspace.CreateUniqueExtractedNote(state.session.Root, dir, baseStem, noteBytes)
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
		if stem != sec.Title {
			linkMarkup = fmt.Sprintf("[[%s|%s]]", stem, sec.Title)
		} else {
			linkMarkup = fmt.Sprintf("[[%s]]", stem)
		}
	} else {
		linkMarkup = fmt.Sprintf("[%s](%s.md)", sec.Title, stem)
	}
	replacement := linkMarkup + newline + newline

	startRune := utf8.RuneCountInString(src[:sec.StartByte])
	endRune := utf8.RuneCountInString(src[:sec.EndByte])
	endCaret := startRune + utf8.RuneCountInString(replacement)
	patch := markdownedit.SourcePatch{Start: sec.StartByte, End: sec.EndByte, Text: replacement}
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
