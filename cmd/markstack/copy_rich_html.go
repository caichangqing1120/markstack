package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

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
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return state.readDocumentOrVaultAsset(current, relative)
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
	source := selectedMarkdownForCopy(state, current)
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return state.readDocumentOrVaultAsset(current, relative)
	}
	var uploadImage func(relative string, data []byte) (string, error)
	if cfg := state.imageHost.cfg; cfg.Mode == imagehost.ModeHTTP || cfg.Mode == imagehost.ModeS3 {
		upload := state.imageHost.upload
		if upload == nil {
			upload = imagehost.Upload
		}
		uploadImage = func(relative string, data []byte) (string, error) {
			name := filepath.Base(filepath.FromSlash(relative))
			if name == "" || name == "." || name == "/" {
				name = "image.png"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			remoteURL, err := upload(ctx, cfg, name, data, imageMimeForExt(filepath.Ext(name)))
			if err != nil {
				return "", err
			}
			if err := imagehost.ValidateURL(remoteURL); err != nil {
				return "", err
			}
			return remoteURL, nil
		}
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
		UploadImage:      uploadImage,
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
		case state.codeBlock.active && state.codeBlock.source == source:
			target = codeInputID
		case state.table.active && state.table.source == source:
			target = tableInputID
		}
		if input := state.fileMenuEditor(target); input != nil {
			selection := input.Selection()
			if selection.Start != selection.End {
				value := input.CommittedString()
				if fragment, ok := state.specialEditorSelectionMarkdown(target, []byte(source), value, selection); ok {
					return fragment
				}
				start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
				return markdownedit.CellText(value[start:end])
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
