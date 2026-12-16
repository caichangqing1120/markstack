package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func shortcutLabel(key string) string {
	if runtime.GOOS == "darwin" {
		if key, ok := strings.CutPrefix(key, "⌥"); ok {
			return "⌥⌘" + key
		}
		return "⌘" + key
	}
	if key, ok := strings.CutPrefix(key, "⇧"); ok {
		return "Ctrl+Shift+" + key
	}
	if key, ok := strings.CutPrefix(key, "⌥"); ok {
		return "Ctrl+Alt+" + key
	}
	return "Ctrl+" + key
}

func (state *model) usesSourceFont() bool {
	current := state.session.Current()
	return state.mode == editMode || current != nil && (current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind)
}

func (state *model) activeFontSize() int {
	if state.usesSourceFont() {
		return state.preferences.SourceSize
	}
	return state.preferences.ReadingSize
}

func (state *model) zoomFont(delta int) {
	if !state.pendingCompositionFocus().IsZero() {
		return
	}
	current := state.activeFontSize()
	size := session.DefaultFontSize
	if delta != 0 {
		size = min(session.MaxFontSize, max(session.MinFontSize, current+delta))
	}
	if size == current {
		return
	}
	next := state.preferences
	message := state.local("正文字号 %dpx", "Editor & reading size %dpx")
	if state.usesSourceFont() {
		next.SourceSize = size
		message = state.local("源码字号 %dpx", "Source text size %dpx")
	} else {
		next.ReadingSize = size
	}
	state.changeSettings(next)
	if state.preferences == next {
		message = fmt.Sprintf(message, size)
		state.showToast(message, message)
	}
}

func (chrome *chromePopoverState) fontWheelNow() time.Time {
	if chrome.fontWheelClock != nil {
		return chrome.fontWheelClock()
	}
	return time.Now()
}

func (state *model) zoomInterface(delta int) {
	if !state.pendingCompositionFocus().IsZero() {
		return
	}
	next := state.preferences
	size := session.DefaultUISize
	if delta == 0 {
		next.UIZoom, next.UITextSize = 0, "medium"
	} else {
		size = min(session.MaxUISize, max(session.MinUISize, int(state.uiSize(session.DefaultUISize)+0.5)+delta))
		next.UIZoom = size
	}
	if next == state.preferences {
		return
	}
	state.changeSettings(next)
	if state.preferences == next && !state.settingsOpen {
		message := i18n.Text(state.effectiveLocale(), "ui.zoom.interface.size", size)
		state.showToast(message, message)
	}
}

func (state *model) scrollFontZoom(event gfx.ScrollEvent) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	uiZoom := event.Modifiers == primaryModifier()|gfx.ModifierAlt
	if state.chrome.fontWheelUI != uiZoom {
		state.chrome.fontWheelUI = uiZoom
		state.chrome.fontWheelDelta = 0
		state.chrome.fontWheelStep = time.Time{}
	}
	if !state.pendingCompositionFocus().IsZero() {
		state.chrome.fontWheelDelta = 0
		return result
	}
	if event.DeltaY == 0 || event.Phase == gfx.ScrollPhaseMomentum || event.Phase == gfx.ScrollPhaseEnd {
		return result
	}
	if event.Precise {
		const threshold = 36
		now := state.chrome.fontWheelNow()
		if now.Sub(state.chrome.fontWheelLast) > 250*time.Millisecond || state.chrome.fontWheelDelta*event.DeltaY < 0 {
			state.chrome.fontWheelDelta = 0
		}
		state.chrome.fontWheelLast = now
		state.chrome.fontWheelDelta += event.DeltaY
		if state.chrome.fontWheelDelta > -threshold && state.chrome.fontWheelDelta < threshold {
			return result
		}
		state.chrome.fontWheelDelta = 0
		if now.Sub(state.chrome.fontWheelStep) < 120*time.Millisecond {
			return result
		}
		state.chrome.fontWheelStep = now
	}
	state.chrome.fontWheelDelta = 0
	state.stopPreviewGlide()
	step := 1
	if event.DeltaY > 0 {
		step = -1
	}
	if uiZoom {
		state.zoomInterface(step)
	} else {
		state.zoomFont(2 * step)
	}
	return result
}

func captionIcon(caption string) (gfx.Icon, bool) {
	switch caption {
	case "×":
		return icons.X, true
	case "✓":
		return icons.Check, true
	case "+":
		return icons.Plus, true
	case "−", "-":
		return icons.Minus, true
	case "‹":
		return icons.ChevronLeft, true
	case "›":
		return icons.ChevronRight, true
	case "⌕":
		return icons.Search, true
	case "↑":
		return icons.ArrowUp, true
	case "↓":
		return icons.ArrowDown, true
	case "←":
		return icons.ArrowLeft, true
	}
	return gfx.Icon{}, false
}

func iconButton(canvas *gfx.Canvas, id gfx.ID, icon gfx.Icon, caption, label string, bounds ui.Rect, active, disabled bool, palette colors, action func()) {
	const btnRadius = float32(7)
	foreground := palette.inkSecondary
	if caption != "" {
		foreground = palette.inkSecondary
	}
	pressed := !disabled && canvas.Pressed() == id
	if disabled {
		foreground = palette.inkDisabled
	} else if active {
		canvas.Rounded(bounds, btnRadius, palette.navSelected)
		foreground = palette.ink
	} else if pressed {
		canvas.Rounded(bounds, btnRadius, palette.pressed)
		foreground = palette.ink
	} else if canvas.Hovered() == id {
		canvas.Rounded(bounds, btnRadius, palette.hover)
		foreground = palette.ink
	}
	const iconSize = iconSizeMD
	iconBounds := ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}
	if caption != "" {
		iconBounds.X = bounds.X + 8
		size := palette.textSize(12)
		canvas.Label(ellipsizeWeight(canvas, caption, bounds.Width-34, size, gfx.WeightMedium), ui.Rect{X: bounds.X + 30, Y: bounds.Y, Width: bounds.Width - 34, Height: bounds.Height}, gfx.TextStyle{Size: size, Weight: gfx.WeightMedium, Color: foreground})
	}
	if pressed {
		iconBounds = iconBounds.Inset(gfx.All(0.45))
	}
	canvas.DrawIcon(icon, iconBounds, foreground)
	if canvas.FocusVisible() == id && !disabled {
		canvas.RoundedBorder(bounds, btnRadius, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Disabled: disabled, Selected: active})
	if !disabled && canvas.Clicked(id) && action != nil {
		action()
	}
}

func segmentButton(canvas *gfx.Canvas, id gfx.ID, icon gfx.Icon, label, hint string, bounds ui.Rect, active, disabled bool, palette colors, action func()) {
	segmentButtonLabeled(canvas, id, icon, "", label, hint, bounds, active, disabled, palette, action)
}

func segmentButtonLabeled(canvas *gfx.Canvas, id gfx.ID, icon gfx.Icon, caption, label, hint string, bounds ui.Rect, active, disabled bool, palette colors, action func()) {
	foreground := palette.muted
	if disabled {
		foreground = palette.inkDisabled
	} else if active {
		foreground = palette.ink
	} else if canvas.Pressed() == id {
		canvas.Rounded(bounds, radiusSM, palette.pressed)
		foreground = palette.ink
	} else if canvas.Hovered() == id {
		canvas.Rounded(bounds, radiusSM, palette.hover)
		foreground = palette.ink
	}
	const iconSize = iconSizeMD
	if caption != "" {
		textSize := palette.textSize(11.5)
		textW := canvas.TextWidthWeight(caption, textSize, gfx.WeightMedium)
		gap := float32(4)
		totalW := min(bounds.Width-10, iconSize+gap+textW)
		startX := bounds.X + (bounds.Width-totalW)/2
		iconBounds := ui.Rect{X: startX, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}
		canvas.DrawIcon(icon, iconBounds, foreground)
		textRect := ui.Rect{X: startX + iconSize + gap, Y: bounds.Y, Width: max(0, bounds.X+bounds.Width-4-(startX+iconSize+gap)), Height: bounds.Height}
		canvas.Label(ellipsizeWeight(canvas, caption, textRect.Width, textSize, gfx.WeightMedium), textRect, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: foreground})
	} else {
		iconBounds := ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}
		canvas.DrawIcon(icon, iconBounds, foreground)
	}
	if canvas.FocusVisible() == id && !disabled {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, Disabled: disabled, Selected: active})
	if !disabled && canvas.Clicked(id) && action != nil {
		action()
	}
}
