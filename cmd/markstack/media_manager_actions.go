package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

func (state *model) paintMediaReferenceRow(canvas *gfx.Canvas, palette colors, index int, document string, row ui.Rect, size float32) {
	id := mediaReferenceRows.At(index)
	if canvas.Hovered() == id || canvas.FocusVisible() == id {
		canvas.Rounded(row, radiusSM, palette.hover)
	}
	canvas.Label(ellipsize(canvas, document, row.Width-16, size), row.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: size, Color: palette.ink})
	canvas.HitWithOptions(id, row, document, gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("双击打开文档", "Double-click to open document")})
	if canvas.Clicked(id) {
		info, _ := canvas.ClickInfo()
		if (info.DoubleClick() || info.Clicks == 0) && filepath.IsLocal(filepath.FromSlash(document)) {
			if state.openFile(filepath.Join(state.media.manager.root, filepath.FromSlash(document))) {
				state.media.closeMediaManager()
			} else {
				state.media.manager.status = state.message
			}
		}
	}
}

func (state *model) canInsertMediaImage() bool {
	current := state.session.Current()
	return current != nil && current.Kind == workspace.MarkdownKind && current.Path != "" && !current.ReadOnly() &&
		state.mode != readMode && state.pendingCompositionFocus().IsZero()
}

func (state *model) insertMediaImage(relative string) error {
	if !state.canInsertMediaImage() || !state.prepareDocumentNavigation() {
		return errors.New(state.local("请先打开可编辑且已保存的 Markdown 文档", "Open a saved, editable Markdown document first"))
	}
	clean := filepath.FromSlash(relative)
	if !filepath.IsLocal(clean) {
		return errors.New(state.local("图片路径无效", "Invalid image path"))
	}
	root, err := os.OpenRoot(state.media.manager.root)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Stat(clean)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New(state.local("图片文件不可用", "Image file is unavailable"))
	}
	current := state.session.Current()
	destination, err := filepath.Rel(filepath.Dir(current.Path), filepath.Join(state.media.manager.root, clean))
	if err != nil {
		return err
	}
	source := current.Text()
	selection := current.Editor.Selection()
	start, end := byteOffsetOfRune(source, selection.Start), byteOffsetOfRune(source, selection.End)
	rendered := false
	prefix, suffix := "", ""
	if state.mode == renderedMode {
		if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok && !state.rich.block.IsCard() {
			start, end = sel.Range()
			rendered = true
		} else {
			start, end, prefix, suffix = formatInsertion(state.formatContext())
		}
	}
	if err := state.session.VerifyMarkdownImagePaste(state.effectiveLocale(), current, start, end); err != nil {
		return err
	}
	imageURL := (&url.URL{Path: filepath.ToSlash(destination)}).String()
	markup := prefix + "![" + markdownmedia.ImageAlt(clean) + "](<" + imageURL + ">)" + suffix
	if err := applyMarkdownImageCommand(current, start, end, markdownImageCommand(current, start, end, markup, rendered)); err != nil {
		return err
	}
	state.media.closeMediaManager()
	state.rich, state.selection = renderedEditor{}, renderedSelection{}
	state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
	state.message = ""
	state.focusRequest = sourceID
	if state.mode == renderedMode {
		state.parseEditableMarkdown(current.Text())
		state.focusRequest = renderedModeID
	}
	state.invalidator.Invalidate()
	return nil
}
