package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/icons"
)

var (
	syncPassphraseScope = controlTree.ID(page, "sync-passphrase-scope")
	syncPassBackdropID  = controlTree.ID(page, "sync-passphrase-backdrop")
	syncCopyPassID      = controlTree.ID(page, "sync-passphrase-copy")
	syncUsePassID       = controlTree.ID(page, "sync-passphrase-use")
	syncCancelPassID    = controlTree.ID(page, "sync-passphrase-cancel")
	syncClosePassID     = controlTree.ID(page, "sync-passphrase-close")
)

func (view settingsView) paintSyncPassphraseDialog(viewport ui.Rect) {
	state, canvas, palette := view.state, view.canvas, view.palette
	form := state.sync.form
	if form == nil || form.generatedPassphrase == "" {
		return
	}
	local := state.local
	canvas.PushLayer(layerSettingsDialog)
	canvas.PushFocusScope(syncPassphraseScope)
	defer canvas.PopLayer()
	defer canvas.PopFocusScope()
	canvas.TrapFocus(syncPassphraseScope)
	canvas.SetInitialFocus(syncCopyPassID)
	canvas.SetEscapeTarget(syncCancelPassID)
	dismiss := func() {
		form.generatedPassphrase = ""
		form.generatedFeedback = toastState{}
	}
	panel, dismissed := paintModalSurface(canvas, palette, viewport, syncPassBackdropID, local("取消生成口令", "Cancel passphrase generation"), true, min(float32(560), viewport.Width-40), min(float32(308), viewport.Height-40), palette.elevated)
	if dismissed {
		dismiss()
		return
	}
	view.label(local("生成的加密口令", "Generated encryption passphrase"), ui.Rect{X: panel.X + 20, Y: panel.Y + 16, Width: panel.Width - 64, Height: 26}, 15, gfx.WeightSemibold, palette.ink)
	iconButton(canvas, syncClosePassID, icons.X, "", local("取消", "Cancel"), ui.Rect{X: panel.Right() - 44, Y: panel.Y + 16, Width: 24, Height: 24}, false, false, palette, dismiss)
	valueBox := ui.Rect{X: panel.X + 20, Y: panel.Y + 56, Width: panel.Width - 40, Height: 48}
	canvas.RoundedBorder(valueBox, radiusMD, 1, palette.borderControl, palette.well)
	size := state.preferences.UISize(16)
	if width := canvas.TextWidthWeight(form.generatedPassphrase, size, gfx.WeightMedium); width > valueBox.Width-24 {
		size *= (valueBox.Width - 24) / width
	}
	canvas.Label(form.generatedPassphrase, valueBox.Inset(gfx.Insets{Left: 12, Right: 12, Top: 8, Bottom: 8}), gfx.TextStyle{Size: size, Weight: gfx.WeightMedium, Color: palette.ink})
	for i, hint := range []string{
		local("请妥善保管；丢失口令后无法解密备份。", "Keep it safe; a lost passphrase cannot decrypt backups."),
		local("旧备份仍需原口令，请勿丢弃。", "Old backups still need their original passphrase."),
		local("“使用此口令”只填入表单，不会自动保存。", "Use fills the form; it does not save automatically."),
	} {
		view.label(hint, ui.Rect{X: panel.X + 20, Y: panel.Y + 116 + float32(i)*20, Width: panel.Width - 40, Height: 20}, 11, gfx.WeightRegular, palette.muted)
	}
	if form.generatedFeedback.label != "" {
		color := palette.success
		if form.generatedFeedback.tone == feedbackError {
			color = palette.danger
		}
		view.label(form.generatedFeedback.label, ui.Rect{X: panel.X + 20, Y: panel.Y + 184, Width: panel.Width - 40, Height: 30}, 11, gfx.WeightMedium, color)
	}
	buttonY := panel.Bottom() - 52
	view.button(syncCancelPassID, local("取消", "Cancel"), ui.Rect{X: panel.X + 20, Y: buttonY, Width: 80, Height: 32}, false, true, dismiss)
	view.button(syncCopyPassID, local("复制口令", "Copy"), ui.Rect{X: panel.Right() - 236, Y: buttonY, Width: 92, Height: 32}, false, true, func() {
		if _, err := vivaapp.SetSensitiveClipboardText(form.generatedPassphrase); err != nil {
			form.generatedFeedback = toastState{label: local("复制口令失败：", "Could not copy passphrase: ") + err.Error(), tone: feedbackError}
			return
		}
		form.generatedFeedback = toastState{label: local("口令已复制，请妥善保存", "Passphrase copied; keep it safe"), tone: feedbackSuccess}
	})
	view.button(syncUsePassID, local("使用此口令", "Use passphrase"), ui.Rect{X: panel.Right() - 132, Y: buttonY, Width: 112, Height: 32}, true, true, func() {
		input := form.fields[syncPassphraseID]
		input.Editor.SetSelection(text.Range{End: input.Editor.RuneCount()})
		input.Editor.Insert(form.generatedPassphrase)
		state.focusRequest = syncPassphraseID
		dismiss()
	})
}
