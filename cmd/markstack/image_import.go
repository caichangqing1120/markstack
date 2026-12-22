package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var imageImportButtons = controlTree.Sub(page, controlTree.Name("image-import"))

type imageImportItem struct {
	data                        []byte
	alt, name, ext              string
	remoteURL                   string
	local, discarded, attempted bool
	err                         error
	scan                        panelScan[string]
}

type imageImportBatch struct {
	document       *session.Document
	editor         *text.Editor
	path, source   string
	start, end     int
	prefix, suffix string
	rendered       bool
	items          []imageImportItem
	cfg            imagehost.Config
	selected       int
	feedback       string
	awaitingApply  bool
}

func (batch *imageImportBatch) original(current *session.Document) bool {
	return current != nil && current == batch.document && editoradapter.Native(current.Editor) == batch.editor && current.Path == batch.path && current.Editor.CommittedString() == batch.source
}

func (batch *imageImportBatch) stop() {
	for index := range batch.items {
		batch.items[index].scan.stop()
	}
}

func readImageImportItems(paths []string) ([]imageImportItem, error) {
	if len(paths) > 32 {
		return nil, errors.New("choose at most 32 images per import")
	}
	items := make([]imageImportItem, 0, len(paths))
	total := 0
	for _, path := range paths {
		data, alt, ext, err := markdownmedia.ReadImageAsset(path)
		if err != nil {
			return nil, err
		}
		total += len(data)
		if total > 64<<20 {
			return nil, errors.New("an image import batch cannot exceed 64 MiB")
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ext
		items = append(items, imageImportItem{data: data, alt: alt, name: name, ext: ext})
	}
	if len(items) == 0 {
		return nil, errors.New("no images selected")
	}
	return items, nil
}

func pickMarkdownImageMarkup(state *model, current *session.Document, start, end int, prefix, suffix string, rendered bool) (string, error) {
	if current.Path == "" {
		return "", errors.New(state.local("请先保存 Markdown 文件，再插入图片", "Save the Markdown file before inserting an image"))
	}
	if err := state.session.VerifyMarkdownImagePaste(state.effectiveLocale(), current, start, end); err != nil {
		return "", err
	}
	source := current.Editor.CommittedString()
	paths, err := vivaapp.OpenFiles(vivaapp.OpenFileOptions{Title: state.local("插入本地图片", "Insert local images"), Filters: []vivaapp.FileFilter{{Name: state.local("图片", "Images"), Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.svg"}}})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	if current != state.session.Current() || current.Editor.CommittedString() != source {
		return "", errors.New(state.local("文档已变化，请重新插入图片", "The document changed; insert the images again"))
	}
	items, err := readImageImportItems(paths)
	if err != nil {
		return "", err
	}
	state.runtime.desktop.ensureCredentialsReady(state)
	if cfg := state.imageHost.cfg; cfg.Mode == imagehost.ModeHTTP || cfg.Mode == imagehost.ModeS3 {
		return "", startImageImport(state, current, start, end, items, prefix, suffix, rendered)
	}
	return localImportMarkup(current, state.imageHost.cfg.Local, items)
}

func imageImportMarkup(alt, destination string) string {
	if strings.ContainsAny(destination, " ()") {
		destination = "<" + destination + ">"
	}
	return "![" + alt + "](" + destination + ")"
}

func defaultLocalImageConfig(cfg imagehost.LocalConfig) bool {
	return (cfg.Layout == "" || cfg.Layout == imagehost.LayoutAssets) && (cfg.Naming == "" || cfg.Naming == imagehost.NamingHash)
}

func writeConfiguredImage(current *session.Document, cfg imagehost.LocalConfig, item *imageImportItem) (string, error) {
	if defaultLocalImageConfig(cfg) {
		return markdownmedia.WriteLocalImageAsset(current.Path, current.SavedLocation(), item.data, item.ext)
	}
	target, err := cfg.Target(current.Path, item.name, item.data, time.Now())
	if err != nil {
		return "", err
	}
	return workspace.WriteImportedAsset(current.Path, current.SavedLocation(), target.AuthorizedRoot, target.Directory, target.Filename, item.data)
}

func localImportMarkup(current *session.Document, cfg imagehost.LocalConfig, items []imageImportItem) (string, error) {
	var parts []string
	for index := range items {
		item := &items[index]
		if item.discarded {
			continue
		}
		destination := item.remoteURL
		if item.local || destination == "" {
			var err error
			destination, err = writeConfiguredImage(current, cfg, item)
			if err != nil {
				return "", err
			}
		}
		parts = append(parts, imageImportMarkup(item.alt, destination))
	}
	return strings.Join(parts, current.Newline()+current.Newline()), nil
}

func pasteConfiguredMarkdownImage(state *model, current *session.Document, start, end int, data []byte, ext string, rendered bool, cfg imagehost.LocalConfig) error {
	if defaultLocalImageConfig(cfg) {
		return pasteLocalMarkdownImageWithExt(current, start, end, data, ext, rendered)
	}
	markup, err := localImportMarkup(current, cfg, []imageImportItem{{data: data, alt: state.local("图片", "Image"), name: "image" + ext, ext: ext, local: true}})
	if err != nil {
		return err
	}
	if !current.FitsSavedSize(len(current.Text()) - (end - start) + len(markup)) {
		return errors.New(state.local("图片引用会超过文档大小限制", "Image references would exceed the document size limit"))
	}
	if err := current.VerifyDisk(); err != nil {
		return err
	}
	return applyMarkdownImageCommand(current, start, end, markdownImageCommand(current, start, end, markup, rendered))
}

func startImageImport(state *model, current *session.Document, start, end int, items []imageImportItem, prefix, suffix string, rendered bool) error {
	if state.imageHost.paste != nil || state.imageHost.batch != nil {
		return errors.New(state.local("请先处理上一次图片导入", "Resolve the previous image import first"))
	}
	if err := state.session.VerifyMarkdownImagePaste(state.effectiveLocale(), current, start, end); err != nil {
		return err
	}
	batch := &imageImportBatch{document: current, editor: editoradapter.Native(current.Editor), path: current.Path, source: current.Editor.CommittedString(), start: start, end: end, items: items, prefix: prefix, suffix: suffix, rendered: rendered, cfg: state.imageHost.cfg}
	state.imageHost.batch = batch
	if batch.cfg.Mode == imagehost.ModeHTTP || batch.cfg.Mode == imagehost.ModeS3 {
		startNextImageImport(state)
		return nil
	}
	for index := range batch.items {
		batch.items[index].local = true
	}
	applyImageImport(state)
	if state.imageHost.batch != nil {
		return errors.New(batch.feedback)
	}
	return nil
}

func startNextImageImport(state *model) {
	batch := state.imageHost.batch
	if batch == nil {
		return
	}
	for index := range batch.items {
		if batch.items[index].scan.ready != nil {
			return
		}
	}
	for index := range batch.items {
		item := &batch.items[index]
		if item.attempted || item.local || item.discarded {
			continue
		}
		item.attempted = true
		upload := state.imageHost.upload
		if upload == nil {
			upload = imagehost.Upload
		}
		cfg, name, data, kind := batch.cfg, item.name, item.data, markdownmedia.ImageMimeForExt(item.ext)
		item.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (string, error) { return upload(ctx, cfg, name, data, kind) })
		return
	}
}

func importBatchReady(batch *imageImportBatch) bool {
	for index := range batch.items {
		item := &batch.items[index]
		if !item.discarded && (!item.local && item.remoteURL == "" || item.scan.ready != nil) {
			return false
		}
	}
	return true
}

func drainImageImport(state *model) {
	batch := state.imageHost.batch
	if batch == nil {
		return
	}
	open := false
	for _, document := range state.session.Tabs {
		if document == batch.document {
			open = true
			break
		}
	}
	if !open {
		batch.stop()
		state.imageHost.batch = nil
		return
	}
	for index := range batch.items {
		item := &batch.items[index]
		result, ready := item.scan.receive()
		if !ready {
			continue
		}
		if result.err == nil {
			result.err = imagehost.ValidateURL(result.data)
		}
		item.err = result.err
		if result.err == nil {
			item.remoteURL = result.data
		} else if batch.cfg.AutoLocalFallback {
			item.local = true
			batch.feedback = state.local("上传失败的图片将按已选偏好保存在本地", "Failed uploads are saved locally using your chosen preference")
		}
	}
	startNextImageImport(state)
	if importBatchReady(batch) {
		if !batch.awaitingApply && batch.original(state.session.Current()) && state.mode != readMode && !state.settingsOpen && state.session.Pending() == nil && state.pendingCompositionFocus().IsZero() {
			applyImageImport(state)
		} else {
			batch.awaitingApply = true
		}
	}
}

func applyImageImport(state *model) {
	batch := state.imageHost.batch
	current := state.session.Current()
	if batch == nil || !importBatchReady(batch) {
		return
	}
	if !batch.original(current) || current.ReadOnly() || state.mode == readMode || !state.pendingCompositionFocus().IsZero() {
		batch.feedback = state.local("原文或文档已变化，请放弃后重新导入", "The source or document changed; discard this batch and import again")
		return
	}
	if err := state.session.VerifyMarkdownImagePaste(state.effectiveLocale(), current, batch.start, batch.end); err != nil {
		batch.feedback = err.Error()
		return
	}
	// Validate the insertion before asset writes; no files are written when the
	// captured source is stale. Collisions reuse identical bytes or add a suffix.
	markup, err := localImportMarkup(current, batch.cfg.Local, batch.items)
	if err != nil {
		batch.feedback = err.Error()
		return
	}
	if markup == "" {
		state.imageHost.batch = nil
		batch.stop()
		return
	}
	markup = batch.prefix + markup + batch.suffix
	candidate := markdownImageCommand(current, batch.start, batch.end, markup, batch.rendered)
	if candidate.Err != nil {
		batch.feedback = candidate.Err.Error()
		return
	}
	if !current.FitsSavedSize(len(batch.source) - (batch.end - batch.start) + len(markup)) {
		batch.feedback = state.local("图片引用会超过文档大小限制", "Image references would exceed the document size limit")
		return
	}
	if err := current.VerifyDisk(); err != nil {
		batch.feedback = err.Error()
		return
	}
	if err := applyMarkdownImageCommand(current, batch.start, batch.end, candidate); err != nil {
		batch.feedback = err.Error()
		return
	}
	state.imageHost.batch = nil
	batch.stop()
	state.rich, state.table, state.codeBlock, state.selection = renderedEditor{}, tableEditor{}, codeBlockEditor{}, renderedSelection{}
	state.media.markdownBlocks = nil
	state.message = ""
	if state.mode == renderedMode {
		state.parseEditableMarkdown(current.Text())
		state.focusRequest = renderedModeID
	} else {
		state.focusRequest = sourceID
	}
	message := fmt.Sprintf(state.local("已插入 %d 张图片", "Inserted %d images"), len(batch.items))
	if batch.feedback != "" {
		message += " · " + batch.feedback
	}
	state.showToast(message, message)
	state.invalidator.Invalidate()
}

func paintImageImportBanner(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) ui.Rect {
	batch := state.imageHost.batch
	if batch == nil {
		return bounds
	}
	rows, used := 1, float32(0)
	for _, width := range []float32{32, 32, 80, 80, 80, 80, 80} {
		if used > 0 && used+width > bounds.Width-24 {
			rows++
			used = 0
		}
		used += width + 6
	}
	height := float32(74 + rows*34)
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: height}, palette.warningBg)
	batch.selected = max(0, min(batch.selected, len(batch.items)-1))
	item := &batch.items[batch.selected]
	label := fmt.Sprintf(state.local("图片导入 %d/%d · %s", "Image import %d/%d · %s"), batch.selected+1, len(batch.items), item.name)
	if item.scan.ready != nil {
		label += state.local(" · 正在上传…", " · Uploading…")
	} else if item.err != nil {
		label += " · " + imagehost.ErrorText(state.local, item.err)
	} else if item.discarded {
		label += state.local(" · 已丢弃", " · Discarded")
	} else if item.local {
		label += state.local(" · 保存本地", " · Save locally")
	} else if item.remoteURL != "" {
		label += state.local(" · 已上传", " · Uploaded")
	}
	view := settingsView{state: state, canvas: canvas, theme: theme, palette: palette}
	view.label(label, ui.Rect{X: bounds.X + 12, Y: bounds.Y + 5, Width: bounds.Width - 24, Height: 26}, 12, gfx.WeightMedium, palette.ink)
	original := batch.original(state.session.Current())
	feedback := batch.feedback
	if !original {
		feedback = state.local("原文已变化，批次不会插入；请放弃后重新导入", "The source changed; this batch cannot be inserted. Discard and import again")
	}
	view.label(feedback, ui.Rect{X: bounds.X + 12, Y: bounds.Y + 32, Width: bounds.Width - 24, Height: 24}, 11, gfx.WeightRegular, palette.muted)
	x := bounds.X + 12
	y := bounds.Y + 66
	button := func(index int, zh, en string, enabled bool, action func()) {
		width := float32(80)
		if index < 2 {
			width = 32
		}
		if x+width > bounds.X+bounds.Width-12 {
			x = bounds.X + 12
			y += 34
		}
		view.button(imageImportButtons.At(index), state.local(zh, en), ui.Rect{X: x, Y: y, Width: width, Height: 28}, false, enabled, action)
		x += width + 6
	}
	button(0, "‹", "‹", batch.selected > 0, func() { batch.selected-- })
	button(1, "›", "›", batch.selected+1 < len(batch.items), func() { batch.selected++ })
	button(2, "重试", "Retry", original && item.err != nil && item.scan.ready == nil && !item.local && !item.discarded, func() { item.err = nil; item.attempted = false; startNextImageImport(state) })
	button(3, "保存本地", "Save local", original && item.scan.ready == nil && !item.local && !item.discarded, func() { item.local = true; item.err = nil })
	button(4, "丢弃此图", "Drop item", item.scan.ready == nil && !item.discarded, func() { item.discarded = true; item.data = nil })
	button(5, "全部放弃", "Discard all", true, func() { batch.stop(); state.imageHost.batch = nil })
	button(6, "插入批次", "Insert batch", original && importBatchReady(batch) && state.mode != readMode && !state.settingsOpen, func() { applyImageImport(state) })
	bounds.Y += height
	bounds.Height = max(0, bounds.Height-height)
	return bounds
}
