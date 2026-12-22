package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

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
