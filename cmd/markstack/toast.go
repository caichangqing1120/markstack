package main

import (
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const toastDuration = 2400 * time.Millisecond

type feedbackTone uint8

const (
	feedbackInfo feedbackTone = iota
	feedbackSuccess
	feedbackWarning
	feedbackError
)

type toastState struct {
	label           string
	expires         time.Duration
	tone            feedbackTone
	savedDocumentID int // nonzero only for a document save confirmation
}

func (state *model) showToast(zh, english string) {
	showFeedback(state, feedbackInfo, zh, english)
}

func showFeedback(state *model, tone feedbackTone, zh, english string) {
	label := state.local(zh, english)
	state.toast = toastState{label: label, tone: tone}
	if tone == feedbackWarning || tone == feedbackError {
		state.message = label
	}
	state.invalidator.Invalidate()
}

func (toast *toastState) paint(canvas *gfx.Canvas, palette colors, viewport ui.Rect, statusHeight float32) {
	if toast.label == "" {
		return
	}
	now := canvas.Now()
	if toast.expires == 0 {
		toast.expires = now + toastDuration
	}
	if now >= toast.expires {
		*toast = toastState{}
		return
	}
	canvas.RequestFrameIn(toast.expires - now)
	canvas.PushLayer(layerToast)
	defer canvas.PopLayer()
	font := palette.textSize(12)
	width := min(viewport.Width-32, canvas.TextWidthWeight(toast.label, font, gfx.WeightMedium)+44)
	pill := ui.Rect{X: viewport.Width - width - 16, Y: viewport.Height - statusHeight - 50, Width: width, Height: 34}
	canvas.Elevate(pill, 17, gfx.ShadowMD)
	canvas.RoundedBorder(pill, 17, 1, palette.borderControl, palette.elevated)
	accent := palette.accent
	switch toast.tone {
	case feedbackSuccess:
		accent = palette.success
	case feedbackWarning:
		accent = palette.warning
	case feedbackError:
		accent = palette.danger
	}
	canvas.Rounded(ui.Rect{X: pill.X + 13, Y: pill.Y + 14, Width: 6, Height: 6}, 3, accent)
	canvas.Label(ellipsize(canvas, toast.label, width-40, font), pill.Inset(gfx.Insets{Left: 27, Right: 13}), gfx.TextStyle{Size: font, Weight: gfx.WeightMedium, Color: palette.ink})
}
