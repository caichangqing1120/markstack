package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/session"
)

func (state *model) paintConfirmation(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	confirmation := state.session.Pending()
	if _, clickPass := canvas.ClickTarget(); !clickPass {
		state.chrome.confirmationShown = confirmation
	}
	if confirmation == nil {
		return
	}
	compositionFocus := state.confirmationCompositionFocus()
	canvas.PushLayer(layerConfirmModal)
	canvas.PushFocusScope(confirmScope)
	backdropID := gfx.ID{}
	if compositionFocus != (gfx.ID{}) {
		backdropID = confirmBackdropID
	}
	width := min(float32(440), viewport.Width-40)
	box, _ := paintModalSurface(canvas, palette, viewport, backdropID, state.local("退出确认背景", "Save dialog backdrop"), false, width, 174, palette.elevated)
	title := state.local("保存对文档的更改？", "Save changes to this document?")
	if state.updates.autoInstall && state.updates.quitPending {
		title = state.local("安装更新前请保存文档", "Save this document before updating")
	}
	canvas.Label(title, ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Label(ellipsizeWeight(canvas, confirmation.Document.Title, width-48, state.preferences.UISize(13), gfx.WeightMedium), ui.Rect{X: box.X + 24, Y: box.Y + 52, Width: width - 48, Height: 22}, gfx.TextStyle{Size: state.preferences.UISize(13), Weight: gfx.WeightMedium, Color: palette.inkSecondary})
	subtitle := confirmation.Document.Path
	if subtitle == "" {
		subtitle = state.local("未保存到磁盘的草稿", "Unsaved draft (not yet on disk)")
	}
	canvas.Label(ellipsize(canvas, subtitle, width-48, state.preferences.UISize(11.5)), ui.Rect{X: box.X + 24, Y: box.Y + 75, Width: width - 48, Height: 18}, gfx.TextStyle{Size: state.preferences.UISize(11.5), Color: palette.muted})
	resolve := func(id gfx.ID, decision session.Decision) func() {
		return func() {
			press := state.chrome.confirmationPress
			state.chrome.confirmationPress = nil
			byKey := canvas.ClickedByKey(id)
			if byKey {
				press = state.chrome.confirmationShown
			}
			if press != nil && *press == *confirmation && (byKey || state.chrome.confirmationButton == id) {
				state.resolve(decision)
			}
		}
	}
	paintStyledButton(canvas, cancelConfirmID, state.local("取消", "Cancel"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 274, Y: box.Y + 118, Width: 74, Height: 32}, btnSecondary, false, false, palette, resolve(cancelConfirmID, session.Cancel))
	if !state.updates.autoInstall {
		paintStyledButton(canvas, discardConfirmID, state.local("不保存", "Discard"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 192, Y: box.Y + 118, Width: 78, Height: 32}, btnDangerSubtle, false, false, palette, resolve(discardConfirmID, session.Discard))
	}
	paintStyledButton(canvas, saveConfirmID, state.local("保存", "Save"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 106, Y: box.Y + 118, Width: 82, Height: 32}, btnPrimary, false, false, palette, resolve(saveConfirmID, session.Save))
	if compositionFocus == (gfx.ID{}) {
		canvas.SetInitialFocus(cancelConfirmID)
		canvas.SetEscapeTarget(cancelConfirmID)
	} else {
		canvas.RequestFocus(compositionFocus)
	}
	canvas.TrapFocus(confirmScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}
