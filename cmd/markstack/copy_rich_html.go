package main

import (
	"fmt"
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
	if state.aux.diag != nil {
		state.aux.diag.IncRichCopy()
	}
	msg := state.local("已复制为富文本 HTML", "Copied as Rich Text HTML")
	state.message = msg
	state.showToast(msg, msg)
	return true
}

// copyActiveForPublish copies the active Markdown document (or selection) formatted
// for a specific publishing target preset: WeChat (公众号), Zhihu (知乎), or Generic.
func copyActiveForPublish(state *model, preset exporthtml.PublishPreset) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		state.message = state.local("当前文档不支持此复制操作", "Current document does not support this publish copy")
		return false
	}
	if state.documentComposing(current) {
		state.message = state.local("请先完成输入法组合再复制", "Finish IME composition before copying")
		return false
	}
	source := current.Editor.CommittedString()
	if state.selection.active && state.mode == renderedMode && current.ID == state.selection.documentID &&
		source == state.selection.source && state.selection.start >= 0 && state.selection.start < state.selection.end && state.selection.end <= len(source) {
		source = source[state.selection.start:state.selection.end]
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	}
	expanded := state.expandDocumentBytesForExport(current, []byte(source))
	theme := exporthtml.ClipboardTheme(state.preferences.RichCopyTheme)
	if preset == exporthtml.PublishWeChat && (theme == "" || theme == exporthtml.ClipboardThemeClassic) {
		theme = exporthtml.ClipboardThemeWechatBlue
	}
	res, err := exporthtml.RenderPublishHTML(expanded, exporthtml.PublishOptions{
		Preset:           preset,
		Theme:            theme,
		CJKVisualSpacing: state.preferences.CJKVisualSpacing,
		CodeLineNumbers:  !state.preferences.HideCodeLineNumbers,
		LoadImage:        loadImage,
	})
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return false
	}
	if err := app.SetClipboardHTML(res.HTML, res.PlainText); err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return false
	}
	if state.aux.diag != nil {
		state.aux.diag.IncRichCopy()
	}
	var msg string
	switch preset {
	case exporthtml.PublishWeChat:
		if len(res.LocalImagesPending) > 0 {
			msg = fmt.Sprintf(state.local("已复制到公众号（含 %d 张本地图片，请先上传图床）", "Copied for WeChat (%d local image(s) need image host upload)"), len(res.LocalImagesPending))
		} else {
			msg = state.local("已复制到公众号（内联样式就绪）", "Copied for WeChat Official Account")
		}
	case exporthtml.PublishZhihu:
		msg = state.local("已复制到知乎（保留 LaTeX 公式）", "Copied for Zhihu (LaTeX preserved)")
	default:
		msg = state.local("已复制富文本（通用预设）", "Copied rich text (Generic preset)")
	}
	state.message = msg
	state.showToast(msg, msg)
	return true
}
