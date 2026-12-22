package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editorcore"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	imagePasteActionID  = controlTree.ID(page, "image-paste-action")
	imagePasteDiscardID = controlTree.ID(page, "image-paste-discard")
)

type pendingImagePaste struct {
	localCfg          imagehost.LocalConfig
	autoLocalFallback bool
	rendered          bool
	document          *session.Document
	editor            *text.Editor
	path              string
	source            string
	start, end        int
	prefix            string
	suffix            string
	image             []byte
	ext               string
	contentType       string
	remoteURL         string
	feedback          string
	scan              panelScan[string]
}

func (state *model) onMarkdownSourceTextEvent(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	current := state.session.Current()
	if current == nil {
		return vivaapp.TextState{}, nil
	}
	if current.Composing() && textSelectionEvent(event) {
		return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
	}
	current.Editor.EnableTentativeComposition()
	before := current.Editor.CommittedString()
	historyTraversal := event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo)
	defer func() {
		if err := current.SyncEncoding(); err != nil {
			state.noteEncodingSaveFailure(current, err)
			state.message = err.Error()
		}
		if !historyTraversal && current.Editor.CommittedString() != before {
			state.rich = renderedEditor{}
			state.selection = renderedSelection{}
		}
	}()
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextMoveWordRight || event.Command == vivaapp.TextMoveLineEnd) && state.aiCtrl().ghostSuggestionValid() {
		if state.aiCtrl().acceptAIGhost(true) {
			return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
		}
	}
	if event.Kind == vivaapp.TextPasteNoText {
		selection := current.Editor.Selection()
		value := current.Text()
		start := byteOffsetOfRune(value, selection.Start)
		end := byteOffsetOfRune(value, selection.End)
		if err := state.pasteMarkdownClipboardImage(current, start, end); err != nil {
			state.message = err.Error()
		} else {
			state.message = ""
		}
		state.invalidator.Invalidate()
		result := vivaapp.TextStateOf(editoradapter.Native(current.Editor))
		result.Redraw = true
		return result, nil
	}
	if historyTraversal && !current.Composing() && len(state.media.renames.Renames[current.ID]) > 0 {
		state.stepMarkdownEdit(current, event.Command == vivaapp.TextUndo)
		return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
	}
	if event.Kind == vivaapp.TextInsert && len(event.Text) == 1 && !event.HasReplacement && state.preferences.SmartPunctuation && !current.Composing() {
		sel := current.Editor.Selection()
		if sel.Start == sel.End {
			caretByte := current.Editor.ByteOffset(sel.Start)
			lineStart := caretByte
			for lineStart > 0 && before[lineStart-1] != '\n' && before[lineStart-1] != '\r' {
				lineStart--
			}
			if !editorcore.SmartPunctBlockedInSource(before, lineStart, caretByte) {
				res := editorcore.TransformSmartPunct(before[lineStart:caretByte], event.Text, state.effectiveLocale().Chinese())
				if res.Matched {
					delRunes := utf8.RuneCountInString(before[caretByte-res.DeleteBeforeBytes : caretByte])
					if delRunes > 0 {
						current.Editor.ReplaceRange(text.Range{Start: sel.Start - delRunes, End: sel.Start}, res.Insert)
					} else {
						current.Editor.Insert(res.Insert)
					}
					state.checkWikiLinkTrigger()
					return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
				}
			}
		}
	}
	if !current.Composing() && event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextInsertNewline || event.Command == vivaapp.TextInsertLineBreak) {
		current.Editor.Insert(current.Newline())
		state.checkWikiLinkTrigger()
		state.aiCtrl().onEditorTypingForGhost()
		return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
	}
	if (event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextInsert) && strings.ContainsAny(event.Text, "\r\n") {
		event.Text = editorcore.NormalizeMarkdownNewlines(event.Text, current.Newline())
	}
	event.Apply(editoradapter.Native(current.Editor))
	state.checkWikiLinkTrigger()
	state.aiCtrl().onEditorTypingForGhost()
	return vivaapp.TextStateOf(editoradapter.Native(current.Editor)), nil
}

func (state *model) insertDroppedMarkdownImages(paths []string, x, y float32) error {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		return errors.New("仅支持将图片拖入 Markdown 文档")
	}
	if current.ReadOnly() || state.mode == readMode {
		return errors.New("只读模式下不能插入图片")
	}
	if current.Path == "" {
		return errors.New("请先保存 Markdown 文件，再插入图片")
	}
	if state.imageHost.paste != nil || state.imageHost.batch != nil {
		return errors.New(state.local("请先处理上一次粘贴的图片", "Resolve the previous image paste first"))
	}
	if !state.flushCardDraft() {
		return errors.New("当前卡片存在未保存草稿，请先处理")
	}
	if _, composing := current.Editor.Composition(); composing {
		return errors.New("请先完成输入法组合，再插入图片")
	}
	if err := current.VerifyDisk(); err != nil {
		return err
	}

	decoded, err := readImageImportItems(paths)
	if err != nil {
		return err
	}

	source := current.Text()
	newline := current.Newline()
	start, end := 0, 0
	renderedInline := false
	switch {
	case state.mode == editMode || state.mode == splitMode:
		selection := current.Editor.Selection()
		start = byteOffsetOfRune(source, selection.Start)
		end = byteOffsetOfRune(source, selection.End)
	case state.mode == renderedMode && state.rich.active && !state.rich.block.IsCard():
		if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok {
			start, end = sel.Range()
			renderedInline = true
		} else {
			start, end = state.droppedRenderedImageOffset(source, y)
		}
	default:
		start, end = state.droppedRenderedImageOffset(source, y)
	}
	_ = x
	if err := state.verifyMarkdownImagePaste(current, start, end); err != nil {
		return err
	}

	prefix, suffix := "", ""
	if !renderedInline {
		prefix, suffix = droppedImageBlockPadding(source, start, end, newline)
	}
	return startImageImport(state, current, start, end, decoded, prefix, suffix, renderedInline)
}

func (state *model) droppedRenderedImageOffset(source string, y float32) (int, int) {
	if len(state.parsed.Blocks) > 0 && len(state.preview.blocks) == len(state.parsed.Blocks) && state.previewRect.Height > 0 {
		baseY := state.previewRect.Y + previewTopInset - state.previewScroll
		for i, layout := range state.preview.blocks {
			top := baseY + layout.top
			bottom := top + layout.height
			if y < top {
				pos := max(0, min(len(source), state.parsed.Blocks[i].Start))
				return pos, pos
			}
			if y <= bottom {
				pos := max(0, min(len(source), state.parsed.Blocks[i].End))
				return pos, pos
			}
		}
	}
	return len(source), len(source)
}

func droppedImageBlockPadding(source string, start, end int, newline string) (string, string) {
	prefix, suffix := "", ""
	if start > 0 {
		before := source[:start]
		switch {
		case strings.HasSuffix(before, "\n\n"), strings.HasSuffix(before, "\r\n\r\n"):
		case strings.HasSuffix(before, "\n"), strings.HasSuffix(before, "\r"):
			prefix = newline
		default:
			prefix = newline + newline
		}
	}
	if end < len(source) {
		after := source[end:]
		switch {
		case strings.HasPrefix(after, "\r\n\r\n"), strings.HasPrefix(after, "\n\n"):
		case strings.HasPrefix(after, "\r\n"), strings.HasPrefix(after, "\n"):
			suffix = newline
		default:
			suffix = newline + newline
		}
	}
	return prefix, suffix
}

func (state *model) pasteMarkdownClipboardImage(document *session.Document, start, end int, rendered ...bool) error {
	if state.imageHost.paste != nil || state.imageHost.batch != nil {
		return errors.New(state.local("请先处理上一次粘贴的图片", "Resolve the previous image paste first"))
	}
	if err := state.verifyMarkdownImagePaste(document, start, end); err != nil {
		return err
	}
	image, err := vivaapp.ClipboardImagePNG()
	if err != nil {
		return err
	}
	if _, err := decodeRichImage(image); err != nil {
		return err
	}
	if cfg := state.imageHost.cfg; cfg.Mode == imagehost.ModeHTTP || cfg.Mode == imagehost.ModeS3 {
		state.startImagePaste(cfg, document, start, end, image, rendered...)
		return nil
	}
	if !defaultLocalImageConfig(state.imageHost.cfg.Local) {
		return pasteConfiguredMarkdownImage(state, document, start, end, image, ".png", len(rendered) > 0 && rendered[0], state.imageHost.cfg.Local)
	}
	return pasteLocalMarkdownImage(document, start, end, image, rendered...)
}

func (state *model) verifyMarkdownImagePaste(document *session.Document, start, end int) error {
	if document == nil || document != state.session.Current() || document.Kind != workspace.MarkdownKind {
		return errors.New(state.local("当前文档不是 Markdown", "The current document is not Markdown"))
	}
	if document.Path == "" {
		return errors.New(state.local("请先保存 Markdown 文件，再粘贴图片", "Save the Markdown file before pasting an image"))
	}
	source := document.Text()
	if start < 0 || end < start || end > len(source) || !utf8.ValidString(source[:start]) || !utf8.ValidString(source[:end]) {
		return errors.New(state.local("图片插入位置无效", "Invalid image insertion position"))
	}
	if _, composing := document.Editor.Composition(); composing {
		return errors.New(state.local("请先完成输入法组合，再粘贴图片", "Finish IME composition before pasting an image"))
	}
	return document.VerifyDisk()
}

func pasteLocalMarkdownImage(document *session.Document, start, end int, image []byte, rendered ...bool) error {
	source := document.Text()
	markup := "![图片](" + workspace.PNGAssetPath(image) + ")"
	candidate := markdownImageCommand(document, start, end, markup, len(rendered) > 0 && rendered[0])
	if candidate.Err != nil {
		return candidate.Err
	}
	if !document.FitsSavedSize(len(source) - (end - start) + len(markup)) {
		return fmt.Errorf("插入图片后文档超过 %d MiB", workspace.MaxDocumentSize>>20)
	}
	if err := writeClipboardPNGAsset(document, image); err != nil {
		return err
	}
	if err := document.VerifyDisk(); err != nil {
		return err
	}
	return applyMarkdownImageCommand(document, start, end, candidate)
}

func (state *model) startImagePaste(cfg imagehost.Config, document *session.Document, start, end int, image []byte, rendered ...bool) {
	_ = state.startImagePasteWithName(cfg, document, start, end, "image.png", image, state.local("正在上传剪贴板图片…", "Uploading clipboard image…"), "", "", rendered...)
}

func (state *model) startImagePasteWithName(cfg imagehost.Config, document *session.Document, start, end int, filename string, image []byte, feedback, prefix, suffix string, rendered ...bool) error {
	if filename == "" {
		filename = "image.png"
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == "" {
		ext = ".png"
	}
	contentType := markdownmedia.ImageMimeForExt(ext)
	bitmap := bytes.Clone(image)
	pending := &pendingImagePaste{
		localCfg: cfg.Local, autoLocalFallback: cfg.AutoLocalFallback,
		document: document, editor: editoradapter.Native(document.Editor), path: document.Path,
		rendered: len(rendered) > 0 && rendered[0],
		source:   document.Text(), start: start, end: end, prefix: prefix, suffix: suffix, image: bitmap,
		ext: ext, contentType: contentType,
		feedback: feedback,
	}
	state.imageHost.paste = pending
	upload := state.imageHost.upload
	if upload == nil {
		upload = imagehost.Upload
	}
	pending.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (string, error) {
		return upload(ctx, cfg, filename, bitmap, contentType)
	})
	return nil
}

func (state *model) drainImagePaste() {
	pending := state.imageHost.paste
	if pending == nil {
		return
	}
	result, ready := pending.scan.receive()
	if !ready {
		return
	}
	if result.err == nil {
		result.err = imagehost.ValidateURL(result.data)
	}
	if result.err != nil {
		pending.feedback = state.imageHostErrorText(result.err)
		if pending.autoLocalFallback && pending.originalPosition(state.session.Current()) && state.mode != readMode && state.pendingCompositionFocus().IsZero() {
			state.applyImagePaste()
		}
		return
	}
	pending.remoteURL = result.data
	if !pending.originalPosition(state.session.Current()) || state.mode == readMode || state.settingsOpen || state.session.Pending() != nil || !state.pendingCompositionFocus().IsZero() {
		pending.feedback = state.local("图片已上传，尚未插入文档", "Image uploaded but not yet inserted")
		return
	}
	state.applyImagePaste()
}

func (pending *pendingImagePaste) originalPosition(document *session.Document) bool {
	return document != nil && document == pending.document && editoradapter.Native(document.Editor) == pending.editor && document.Path == pending.path && document.Editor.CommittedString() == pending.source
}

func (state *model) applyImagePaste() {
	pending := state.imageHost.paste
	document := state.session.Current()
	if pending == nil || pending.scan.ready != nil || document == nil || !state.pendingCompositionFocus().IsZero() {
		return
	}
	start, end := pending.start, pending.end
	if !pending.originalPosition(document) {
		if state.mode != editMode && state.mode != splitMode {
			return
		}
		start = byteOffsetOfRune(document.Text(), document.Editor.Caret())
		end = start
	}
	if err := state.verifyMarkdownImagePaste(document, start, end); err != nil {
		pending.feedback = err.Error()
		return
	}
	if pending.remoteURL == "" {
		if err := pasteConfiguredMarkdownImage(state, document, start, end, pending.image, pending.ext, pending.rendered && pending.originalPosition(document), pending.localCfg); err != nil {
			pending.feedback = state.local("无法保存本地图片：", "Couldn't save local image: ") + err.Error()
			return
		}
	} else {
		markup := pending.prefix + "![image](<" + pending.remoteURL + ">)" + pending.suffix
		if !document.FitsSavedSize(len(document.Text()) - (end - start) + len(markup)) {
			pending.feedback = fmt.Sprintf(state.local("插入图片后文档超过 %d MiB", "Inserting the image would exceed the %d MiB document limit"), workspace.MaxDocumentSize>>20)
			return
		}
		candidate := markdownImageCommand(document, start, end, markup, pending.rendered && pending.originalPosition(document))
		err := applyMarkdownImageCommand(document, start, end, candidate)
		if err != nil {
			pending.feedback = state.local("无法在此处插入图片", "Couldn't insert the image here")
			return
		}
	}
	state.imageHost.clearImagePaste()
	state.message = ""
	state.rich, state.selection = renderedEditor{}, renderedSelection{}
	if state.mode == renderedMode || state.mode == readMode {
		state.parseEditableMarkdown(document.Text())
		if state.mode == readMode {
			state.focusRequest = readModeID
		} else {
			state.focusRequest = renderedModeID
		}
	} else {
		state.focusRequest = sourceID
	}
	state.invalidator.Invalidate()
}
