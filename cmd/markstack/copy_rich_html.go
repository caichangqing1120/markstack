package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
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
	source := selectedMarkdownForCopy(state, current)
	state.copyMarkdownAsRichHTML(source)
}

func (state *model) copyMarkdownAsRichHTML(markdown string) bool {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		state.message = state.local("当前文档不支持复制为富文本 HTML", "Current document does not support Copy as Rich Text HTML")
		return false
	}
	state.imageHost.publish.stop()
	expanded := state.expandDocumentBytesForExport(current, []byte(markdown))
	expanded, loadImage, err := prepareExportMedia(state, current, expanded)
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return false
	}
	richHTML, plainAlt, err := exporthtml.RenderClipboardHTMLWithTheme(expanded, exporthtml.ClipboardTheme(state.preferences.RichCopyTheme), loadImage)
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return false
	}
	richHTML = strings.ReplaceAll(richHTML, "\x00", "")
	plainAlt = strings.ReplaceAll(plainAlt, "\x00", "")
	if err := vivaapp.SetClipboardHTML(richHTML, plainAlt); err != nil {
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

type publishCopyResult struct {
	preset exporthtml.PublishPreset
	render exporthtml.PublishResult
}

// copyActiveForPublish starts a copy of the active Markdown document or selection.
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
	state.imageHost.publish.stop()
	source := selectedMarkdownForCopy(state, current)
	expanded := state.expandDocumentBytesForExport(current, []byte(source))
	expanded, loadImage, err := prepareDocumentMedia(state, current, expanded, false)
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return false
	}
	theme := exporthtml.ClipboardTheme(state.preferences.RichCopyTheme)
	if preset == exporthtml.PublishWeChat && (theme == "" || theme == exporthtml.ClipboardThemeClassic) {
		theme = exporthtml.ClipboardThemeWechatBlue
	}
	opts := exporthtml.PublishOptions{
		Preset:           preset,
		Theme:            theme,
		CJKVisualSpacing: state.preferences.CJKVisualSpacing,
		CodeLineNumbers:  !state.preferences.HideCodeLineNumbers,
		LoadImage:        loadImage,
	}
	cfg := state.imageHost.cfg
	if preset != exporthtml.PublishWeChat || cfg.Mode != imagehost.ModeHTTP && cfg.Mode != imagehost.ModeS3 {
		res, err := exporthtml.RenderPublishHTML(expanded, opts)
		return finishPublishCopy(state, preset, res, err)
	}
	cfg.HTTP.Headers = maps.Clone(cfg.HTTP.Headers)
	upload := state.imageHost.upload
	if upload == nil {
		upload = imagehost.Upload
	}
	state.imageHost.publish.start(state.invalidator.Invalidate, func(ctx context.Context) (publishCopyResult, error) {
		opts.UploadImage = func(relative string, data []byte) (string, error) {
			return uploadPublicationImage(ctx, cfg, upload, relative, data)
		}
		res, err := exporthtml.RenderPublishHTML(expanded, opts)
		return publishCopyResult{preset: preset, render: res}, err
	})
	state.message = state.local("正在准备发布复制，图片在后台上传…", "Preparing publish copy; uploading images in the background…")
	return true
}

func uploadPublicationImage(ctx context.Context, cfg imagehost.Config, upload func(context.Context, imagehost.Config, string, []byte, string) (string, error), relative string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	name := filepath.Base(filepath.FromSlash(relative))
	if name == "" || name == "." || name == "/" {
		name = "image.png"
	}
	uploadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	mime := imageMimeForExt(filepath.Ext(name))
	if detected := http.DetectContentType(data); strings.HasPrefix(detected, "image/") {
		mime = detected
	}
	remoteURL, err := upload(uploadCtx, cfg, name, data, mime)
	if err != nil {
		return "", err
	}
	if err := imagehost.ValidateURL(remoteURL); err != nil {
		return "", err
	}
	return remoteURL, nil
}

func drainPublishCopy(state *model) {
	if result, ready := state.imageHost.publish.receive(); ready {
		finishPublishCopy(state, result.data.preset, result.data.render, result.err)
	}
}

func finishPublishCopy(state *model, preset exporthtml.PublishPreset, res exporthtml.PublishResult, err error) bool {
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return false
	}
	if err := vivaapp.SetClipboardHTML(res.HTML, res.PlainText); err != nil {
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
		if len(res.LocalImagesPending) > 0 && res.UploadedCount > 0 {
			msg = fmt.Sprintf(state.local("已复制到公众号（已上传 %d 张，另有 %d 张本地图片待上传）", "Copied for WeChat (%d uploaded, %d local image(s) pending)"), res.UploadedCount, len(res.LocalImagesPending))
		} else if len(res.LocalImagesPending) > 0 {
			msg = fmt.Sprintf(state.local("已复制到公众号（含 %d 张本地图片，请先上传图床）", "Copied for WeChat (%d local image(s) need image host upload)"), len(res.LocalImagesPending))
		} else if res.UploadedCount > 0 {
			msg = fmt.Sprintf(state.local("已复制到公众号（已自动上传 %d 张图片）", "Copied for WeChat (%d image(s) uploaded)"), res.UploadedCount)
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

func selectedMarkdownForCopy(state *model, current *session.Document) string {
	source := current.Editor.CommittedString()
	// Cross-block canvas selection.
	if state.selection.active && state.mode == renderedMode && current.ID == state.selection.documentID &&
		source == state.selection.source && state.selection.start >= 0 && state.selection.start < state.selection.end && state.selection.end <= len(source) {
		return source[state.selection.start:state.selection.end]
	}
	// The code editor and table cell own selections separately from the prose editor.
	if state.mode == renderedMode {
		var target gfx.ID
		switch {
		case state.codeBlock.active && state.codeBlock.documentID == current.ID && state.codeBlock.source == source:
			target = codeInputID
		case state.table.active && state.table.documentID == current.ID && state.table.source == source:
			target = tableInputID
		}
		if input := state.fileMenuEditor(target); input != nil {
			selection := input.Selection()
			selection.Start, selection.End = min(selection.Start, selection.End), max(selection.Start, selection.End)
			if selection.Start != selection.End {
				value := input.CommittedString()
				start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
				if start >= 0 && start < end && end <= len(value) {
					block := state.codeBlock.block
					if target == codeInputID && block.Code.Math && block.Code.Editable && value == block.Code.Visible &&
						block.Start >= 0 && block.Start < block.End && block.End <= len(source) {
						// Keep a partial LaTeX selection inside its complete formula.
						return source[block.Start:block.End]
					}
					if fragment, ok := specialEditorSelectionMarkdown(state, target, []byte(source), value, selection); ok {
						return fragment
					}
					if target == tableInputID {
						return markdownedit.CellText(value[start:end])
					}
					return source
				}
			}
		}
	}
	// Single-block prose selection.
	if state.mode == renderedMode && state.rich.active && state.rich.documentID == current.ID && state.rich.input != nil && state.rich.source == source {
		sel := state.rich.input.Selection()
		if sel.Start != sel.End {
			val := state.rich.input.CommittedString()
			fromByte := byteOffsetOfRune(val, min(sel.Start, sel.End))
			toByte := byteOffsetOfRune(val, max(sel.Start, sel.End))
			if fromByte >= 0 && fromByte < toByte && toByte <= len(val) {
				if state.rich.virtual || state.rich.block.IsCard() {
					return val[fromByte:toByte]
				}
				loc := markdownedit.NewLocator([]byte(source))
				if bi := loc.BlockAt(state.rich.block.Start); bi >= 0 && bi < len(loc.Blocks) && loc.Blocks[bi].Visible == val {
					if fromByte == 0 && toByte == len(val) {
						bs, be := loc.Spans[bi].Start, state.rich.block.End
						if bs >= 0 && bs < be && be <= len(source) {
							return source[bs:be]
						}
					}
					s := loc.VisibleToSource(bi, fromByte)
					e := loc.VisibleToSourceUpstream(bi, toByte)
					for _, inl := range loc.Blocks[bi].Inlines {
						if inl.Kind != "block-marker" && s == inl.Content.Start && e == inl.Content.End {
							s, e = inl.Span.Start, inl.Span.End
						}
					}
					if s >= 0 && s < e && e <= len(source) {
						return source[s:e]
					}
				}
				return val[fromByte:toByte]
			}
		}
	}
	// Source or split mode selection.
	if state.mode == editMode || state.mode == splitMode {
		sel := current.Editor.Selection()
		if sel.Start != sel.End {
			from := current.Editor.ByteOffset(min(sel.Start, sel.End))
			to := current.Editor.ByteOffset(max(sel.Start, sel.End))
			if from >= 0 && from < to && to <= len(source) {
				return source[from:to]
			}
		}
	}
	return source
}
