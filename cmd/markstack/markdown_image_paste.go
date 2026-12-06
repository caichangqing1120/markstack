package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/editorcore"
	"markstack/internal/imagehost"
	mdcommand "markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	imagePasteActionID  = controlTree.ID(page, "image-paste-action")
	imagePasteDiscardID = controlTree.ID(page, "image-paste-discard")
)

type pendingImagePaste struct {
	rendered   bool
	document   *session.Document
	editor     *text.Editor
	path       string
	source     string
	start, end int
	prefix     string
	suffix     string
	image      []byte
	remoteURL  string
	feedback   string
	scan       panelScan[string]
}

func (state *model) onMarkdownSourceTextEvent(event app.TextEvent) (app.TextState, error) {
	current := state.session.Current()
	if current == nil {
		return app.TextState{}, nil
	}
	before := current.Editor.CommittedString()
	historyTraversal := event.Kind == app.TextCommandEvent && (event.Command == app.TextUndo || event.Command == app.TextRedo)
	defer func() {
		if !historyTraversal && current.Editor.CommittedString() != before {
			state.rich = renderedEditor{}
			state.selection = renderedSelection{}
		}
	}()
	if event.Kind == app.TextCommandEvent && (event.Command == app.TextMoveWordRight || event.Command == app.TextMoveLineEnd) && state.ghostSuggestionValid() {
		if state.acceptAIGhost(true) {
			return app.TextStateOf(current.Editor), nil
		}
	}
	if event.Kind == app.TextPasteNoText {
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
		result := app.TextStateOf(current.Editor)
		result.Redraw = true
		return result, nil
	}
	if historyTraversal && !current.Composing() && len(state.media.imageRenames[current.ID]) > 0 {
		state.stepMarkdownEdit(current, event.Command == app.TextUndo)
		return app.TextStateOf(current.Editor), nil
	}
	if event.Kind == app.TextInsert && len(event.Text) == 1 && state.preferences.SmartPunctuation && !current.Composing() {
		sel := current.Editor.Selection()
		if sel.Start == sel.End {
			caretByte := current.Editor.ByteOffset(sel.Start)
			lineStart := caretByte
			for lineStart > 0 && before[lineStart-1] != '\n' && before[lineStart-1] != '\r' {
				lineStart--
			}
			res := editorcore.TransformSmartPunct(before[lineStart:caretByte], event.Text, !state.systemEnglish && state.preferences.Language != "en")
			if res.Matched {
				delRunes := utf8.RuneCountInString(before[caretByte-res.DeleteBeforeBytes : caretByte])
				if delRunes > 0 {
					current.Editor.ReplaceRange(text.Range{Start: sel.Start - delRunes, End: sel.Start}, res.Insert)
				} else {
					current.Editor.Insert(res.Insert)
				}
				state.checkWikiLinkTrigger()
				return app.TextStateOf(current.Editor), nil
			}
		}
	}
	event.Apply(current.Editor)
	state.checkWikiLinkTrigger()
	state.onEditorTypingForGhost()
	return app.TextStateOf(current.Editor), nil
}

func isSupportedDropImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return true
	default:
		return false
	}
}

func sanitizeMarkdownImageAlt(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '[', ']', '(', ')', 0:
			return -1
		default:
			return r
		}
	}, base)
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "图片"
	}
	return clean
}

func readMarkdownImageFile(path string) ([]byte, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, "", workspace.ErrOutsideWorkspace
	}
	if !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return nil, "", workspace.ErrAssetTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (8<<20)+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > 8<<20 {
		return nil, "", workspace.ErrAssetTooLarge
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > 4096 || config.Height > 4096 || config.Width > (8<<20)/config.Height {
		return nil, "", workspace.ErrAssetTooLarge
	}
	if format != "png" {
		bitmap, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, "", err
		}
		var output bytes.Buffer
		if err := png.Encode(&output, bitmap); err != nil {
			return nil, "", err
		}
		data = output.Bytes()
	}
	return data, sanitizeMarkdownImageAlt(path), nil
}

func (state *model) pickMarkdownImage(document *session.Document) (string, error) {
	if document.Path == "" {
		return "", errors.New("请先保存 Markdown 文件，再插入图片")
	}
	if err := document.VerifyDisk(); err != nil {
		return "", err
	}
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: "插入本地图片", Filters: []app.FileFilter{{Name: "图片", Pattern: "*.png;*.jpg;*.jpeg;*.gif"}}})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	data, _, err := readMarkdownImageFile(paths[0])
	if err != nil {
		return "", err
	}
	return workspace.WritePNGAsset(document.Path, document.SavedLocation(), data)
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
	if state.imageHost.paste != nil {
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

	type decodedImage struct {
		data []byte
		alt  string
		name string
	}
	decoded := make([]decodedImage, 0, len(paths))
	for _, path := range paths {
		data, alt, err := readMarkdownImageFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ".png"
		decoded = append(decoded, decodedImage{data: data, alt: alt, name: name})
	}
	if len(decoded) == 0 {
		return errors.New("没有可插入的图片")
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
		if sel, ok := state.markdownCommandSelection(app.TextEvent{}); ok {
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
	if cfg := state.imageHost.cfg; cfg.Mode == imagehost.ModeHTTP || cfg.Mode == imagehost.ModeS3 {
		if len(decoded) > 1 {
			return errors.New("云端图片上传模式下每次仅支持拖入单张图片")
		}
		if err := state.startImagePasteWithName(cfg, current, start, end, decoded[0].name, decoded[0].data, state.local("正在上传拖入的图片…", "Uploading dropped image…"), prefix, suffix, renderedInline); err != nil {
			return err
		}
		state.message = ""
		return nil
	}

	parts := make([]string, len(decoded))
	for i, img := range decoded {
		parts[i] = "![" + img.alt + "](" + workspace.PNGAssetPath(img.data) + ")"
	}
	markup := prefix + strings.Join(parts, newline+newline) + suffix
	candidate := markdownImageCommand(current, start, end, markup, renderedInline)
	if candidate.Err != nil {
		return candidate.Err
	}
	if !current.FitsSavedSize(len(source) - (end - start) + len(markup)) {
		return errors.New("插入图片后文档超过 16 MiB")
	}
	for _, img := range decoded {
		if err := writeClipboardPNGAsset(current, img.data); err != nil {
			return err
		}
	}
	if err := current.VerifyDisk(); err != nil {
		return err
	}
	if err := applyMarkdownImageCommand(current, start, end, candidate); err != nil {
		return err
	}
	state.rich = renderedEditor{}
	state.table = tableEditor{}
	state.codeBlock = codeBlockEditor{}
	state.selection = renderedSelection{}
	state.message = ""
	if state.mode == renderedMode {
		state.parseEditableMarkdown(current.Text())
		state.focusRequest = renderedModeID
	} else {
		state.focusRequest = sourceID
	}
	if len(decoded) == 1 {
		state.showToast("已插入图片到 assets/", "Inserted image into assets/")
	} else {
		state.showToast(fmt.Sprintf("已插入 %d 张图片到 assets/", len(decoded)), fmt.Sprintf("Inserted %d images into assets/", len(decoded)))
	}
	return nil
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
	if state.imageHost.paste != nil {
		return errors.New(state.local("请先处理上一次粘贴的图片", "Resolve the previous image paste first"))
	}
	if err := state.verifyMarkdownImagePaste(document, start, end); err != nil {
		return err
	}
	image, err := app.ClipboardImagePNG()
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
	return pasteLocalMarkdownImage(document, start, end, image, rendered...)
}

func (state *model) verifyMarkdownImagePaste(document *session.Document, start, end int) error {
	if document == nil || document != state.session.Current() || document.Kind != workspace.MarkdownKind {
		return errors.New("当前文档不是 Markdown")
	}
	if document.Path == "" {
		return errors.New("请先保存 Markdown 文件，再粘贴图片")
	}
	source := document.Text()
	if start < 0 || end < start || end > len(source) || !utf8.ValidString(source[:start]) || !utf8.ValidString(source[:end]) {
		return errors.New("图片插入位置无效")
	}
	if _, composing := document.Editor.Composition(); composing {
		return errors.New("请先完成输入法组合，再粘贴图片")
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
		return errors.New("插入图片后文档超过 16 MiB")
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
	bitmap := bytes.Clone(image)
	pending := &pendingImagePaste{
		document: document, editor: document.Editor, path: document.Path,
		rendered: len(rendered) > 0 && rendered[0],
		source:   document.Text(), start: start, end: end, prefix: prefix, suffix: suffix, image: bitmap,
		feedback: feedback,
	}
	state.imageHost.paste = pending
	upload := state.imageHost.upload
	if upload == nil {
		upload = imagehost.Upload
	}
	pending.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (string, error) {
		return upload(ctx, cfg, filename, bitmap, "image/png")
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
	return document != nil && document == pending.document && document.Editor == pending.editor && document.Path == pending.path && document.Editor.CommittedString() == pending.source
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
		if err := pasteLocalMarkdownImage(document, start, end, pending.image, pending.rendered && pending.originalPosition(document)); err != nil {
			pending.feedback = state.local("无法保存本地图片：", "Couldn't save local image: ") + err.Error()
			return
		}
	} else {
		markup := pending.prefix + "![image](<" + pending.remoteURL + ">)" + pending.suffix
		if !document.FitsSavedSize(len(document.Text()) - (end - start) + len(markup)) {
			pending.feedback = state.local("插入图片后文档超过 16 MiB", "Inserting the image would exceed the 16 MiB document limit")
			return
		}
		candidate := markdownImageCommand(document, start, end, markup, pending.rendered && pending.originalPosition(document))
		err := applyMarkdownImageCommand(document, start, end, candidate)
		if err != nil {
			pending.feedback = state.local("无法在此处插入图片", "Couldn't insert the image here")
			return
		}
	}
	state.clearImagePaste()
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

func (state *model) clearImagePaste() {
	if pending := state.imageHost.paste; pending != nil {
		pending.scan.stop()
		state.imageHost.paste = nil
	}
}

func (state *model) paintImagePasteBanner(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) ui.Rect {
	pending := state.imageHost.paste
	if pending == nil {
		return bounds
	}
	document := state.session.Current()
	original := pending.originalPosition(document)
	ready := pending.scan.ready == nil
	canInsert := document != nil && document.Path != "" && document.Kind == workspace.MarkdownKind && !document.ReadOnly() &&
		(original || state.mode == editMode || state.mode == splitMode) && state.pendingCompositionFocus().IsZero()
	local := state.local
	action := local("保存到本地", "Save Locally")
	if pending.remoteURL != "" {
		action = local("插入已上传图片", "Insert Uploaded Image")
	}
	if !original {
		if pending.remoteURL == "" {
			action = local("保存到此处", "Save Locally Here")
		} else {
			action = local("插入到此处", "Insert Here")
		}
	}
	label := pending.feedback
	dismiss := local("放弃", "Discard")
	if !ready {
		dismiss = local("取消", "Cancel")
	} else if !canInsert {
		label += local(" · 需在已保存的 Markdown 源码中插入", " · Open a saved Markdown source to insert")
	}
	bg, line := palette.selected.WithAlpha(0.55), palette.accent.WithAlpha(0.22)
	if ready && pending.remoteURL == "" {
		bg, line = palette.warningBg, palette.warning.WithAlpha(0.28)
	}
	height, labelWidth, actionsY := float32(38), bounds.Width-260, bounds.Y+5
	if bounds.Width < 580 && ready {
		height, labelWidth, actionsY = 68, bounds.Width-28, bounds.Y+33
	} else if !ready {
		labelWidth = bounds.Width - 100
	}
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: height}, bg)
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + height - 1, Width: bounds.Width, Height: 1}, line)
	view := settingsView{state: state, canvas: canvas, theme: theme, palette: palette}
	view.label(label, ui.Rect{X: bounds.X + 14, Y: bounds.Y + 4, Width: labelWidth, Height: 28}, 12, gfx.WeightMedium, palette.ink)
	dismissBounds := ui.Rect{X: bounds.X + bounds.Width - 82, Y: actionsY, Width: 70, Height: 28}
	if ready {
		paintStyledButton(canvas, imagePasteActionID, action, "", gfx.Icon{}, ui.Rect{X: dismissBounds.X - 160, Y: actionsY, Width: 152, Height: 28}, btnPrimary, false, !canInsert, palette, state.applyImagePaste)
	}
	paintStyledButton(canvas, imagePasteDiscardID, dismiss, "", gfx.Icon{}, dismissBounds, btnSecondary, false, false, palette, state.clearImagePaste)
	bounds.Y += height
	bounds.Height = max(0, bounds.Height-height)
	return bounds
}

func writeClipboardPNGAsset(document *session.Document, image []byte) error {
	_, err := workspace.WritePNGAsset(document.Path, document.SavedLocation(), image)
	if errors.Is(err, workspace.ErrAssetContentConflict) {
		return errors.New("同名图片文件已存在，内容不同")
	}
	return err
}

// Rendered image insertion uses the same paired-marker repairs as text paste.
// Source/split insertion retains its literal source-range contract.
func markdownImageCommand(d *session.Document, start, end int, markup string, rendered bool) mdcommand.Result {
	before := editing.TextSelection(start, end)
	if rendered {
		return mdcommand.InsertMarkdown([]byte(d.Text()), before, markup, d.Newline())
	}
	return mdcommand.Result{Patches: []mdcommand.Patch{{Start: start, End: end, Text: markup}}, Sel: editing.TextSelection(start+len(markup), start+len(markup))}
}
func applyMarkdownImageCommand(d *session.Document, start, end int, r mdcommand.Result) error {
	if r.Err != nil {
		return r.Err
	}
	source := d.Text()
	next := mdcommand.Apply([]byte(source), r.Patches)
	if !d.FitsSavedSize(len(next)) {
		return errors.New("插入图片后文档超过 16 MiB")
	}
	patches := make([]session.Patch, len(r.Patches))
	for i, p := range r.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	return d.ApplyPatches(patches, sourceRuneRange(source, editing.TextSelection(start, end)), sourceRuneRange(string(next), r.Sel))
}
