package main

import (
	"errors"
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/markdownmedia"

	mdcommand "markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *imageHostState) clearImagePaste() {
	if state.batch != nil {
		state.batch.stop()
		state.batch = nil
	}
	if pending := state.paste; pending != nil {
		pending.scan.stop()
		state.paste = nil
	}
}
func (state *model) paintImagePasteBanner(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) ui.Rect {
	if state.imageHost.batch != nil {
		return paintImageImportBanner(state, canvas, theme, palette, bounds)
	}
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
	paintStyledButton(canvas, imagePasteDiscardID, dismiss, "", gfx.Icon{}, dismissBounds, btnSecondary, false, false, palette, state.imageHost.clearImagePaste)
	bounds.Y += height
	bounds.Height = max(0, bounds.Height-height)
	return bounds
}
func pasteLocalMarkdownImageWithExt(document *session.Document, start, end int, image []byte, ext string, rendered bool) error {
	if ext == "" || ext == ".png" {
		return pasteLocalMarkdownImage(document, start, end, image, rendered)
	}
	source := document.Text()
	markup := "![图片](" + markdownmedia.LocalImageAssetPath(image, ext) + ")"
	candidate := markdownImageCommand(document, start, end, markup, rendered)
	if candidate.Err != nil {
		return candidate.Err
	}
	if !document.FitsSavedSize(len(source) - (end - start) + len(markup)) {
		return fmt.Errorf("插入图片后文档超过 %d MiB", workspace.MaxDocumentSize>>20)
	}
	if err := writeClipboardImageAsset(document, image, ext); err != nil {
		return err
	}
	if err := document.VerifyDisk(); err != nil {
		return err
	}
	return applyMarkdownImageCommand(document, start, end, candidate)
}
func writeClipboardImageAsset(document *session.Document, image []byte, ext string) error {
	_, err := markdownmedia.WriteLocalImageAsset(document.Path, document.SavedLocation(), image, ext)
	if errors.Is(err, workspace.ErrAssetContentConflict) {
		return errors.New("同名图片文件已存在，内容不同")
	}
	return err
}
func writeClipboardPNGAsset(document *session.Document, image []byte) error {
	return writeClipboardImageAsset(document, image, ".png")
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
		return fmt.Errorf("插入图片后文档超过 %d MiB", workspace.MaxDocumentSize>>20)
	}
	patches := make([]session.Patch, len(r.Patches))
	for i, p := range r.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	return d.ApplyPatches(patches, sourceRuneRange(source, editing.TextSelection(start, end)), sourceRuneRange(string(next), r.Sel))
}
