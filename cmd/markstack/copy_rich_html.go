package main

import (
	"os"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/exporthtml"
	"markstack/internal/workspace"
)

func (state *model) copyActiveAsRichHTML() {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		state.message = state.local("当前文档不支持复制为富文本 HTML", "Current document does not support Copy as Rich Text HTML")
		return
	}
	if state.documentComposing(current) {
		state.message = state.local("请先完成输入法组合，再复制为富文本 HTML", "Finish composing text before copying as Rich Text HTML")
		return
	}
	source := current.Editor.CommittedString()
	if state.selection.active && state.mode == renderedMode && current.ID == state.selection.documentID &&
		source == state.selection.source && state.selection.start >= 0 && state.selection.start < state.selection.end && state.selection.end <= len(source) {
		source = source[state.selection.start:state.selection.end]
	}
	state.copyMarkdownAsRichHTML(source)
}

func (state *model) copyMarkdownAsRichHTML(markdown string) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		state.message = state.local("当前文档不支持复制为富文本 HTML", "Current document does not support Copy as Rich Text HTML")
		return false
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	}
	expanded := state.expandDocumentBytesForExport(current, []byte(markdown))
	richHTML, plainAlt, err := exporthtml.RenderClipboardHTMLWithTheme(expanded, exporthtml.ClipboardTheme(state.preferences.RichCopyTheme), loadImage)
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return false
	}
	richHTML = strings.ReplaceAll(richHTML, "\x00", "")
	plainAlt = strings.ReplaceAll(plainAlt, "\x00", "")
	if err := app.SetClipboardHTML(richHTML, plainAlt); err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return false
	}
	msg := state.local("已复制为富文本 HTML", "Copied as Rich Text HTML")
	state.message = msg
	state.showToast(msg, msg)
	return true
}
