package main

import (
	"fmt"
	"math"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/themepack"
)

// paintThemePreviewCard renders a miniature whole-workbench preview card with sidebar strip,
// 3 window dots, paper canvas, accent heading rule, prose rules, title footer, and active check badge.
func paintThemePreviewCard(canvas *gfx.Canvas, id gfx.ID, box ui.Rect, spec themepack.Family, dark, active, enabled bool, title string, palette colors, onClick func()) {
	if canvas == nil || box.Width <= 0 || box.Height <= 0 {
		return
	}
	if title == "" {
		title = spec.En
	}
	v := spec.Variant(dark)
	paper := hexRGB(v.Paper)
	sidebar := hexRGB(v.Sidebar)
	bar := hexRGB(v.Bar)
	ink := hexRGB(v.Ink)
	muted := hexRGB(v.Muted)
	accent := hexRGB(v.Accent)
	accentFill := hexRGB(v.AccentFill)
	divider := ink.WithAlpha(0.10)

	hovered := enabled && !id.IsZero() && canvas.Hovered() == id
	pressed := enabled && !id.IsZero() && canvas.Pressed() == id

	labelBandH := float32(22)
	if box.Height < 56 {
		labelBandH = max(16, float32(math.Round(float64(box.Height*0.38))))
	}
	previewH := max(14, box.Height-labelBandH)

	canvas.Rounded(box, radiusMD, paper)
	canvas.ClipRounded(box, radiusMD)
	{
		sideW := max(15, min(30, float32(math.Round(float64(box.Width*0.25)))))
		canvas.Fill(ui.Rect{X: box.X, Y: box.Y, Width: sideW, Height: previewH}, sidebar)
		canvas.Fill(ui.Rect{X: box.X + sideW, Y: box.Y, Width: 1, Height: previewH}, divider)

		// 3 miniature window dots
		dotY := box.Y + min(6, max(3.5, previewH*0.16))
		dotStep := min(float32(4.5), max(3.2, (sideW-8)/3))
		for i, alpha := range []float32{0.46, 0.34, 0.24} {
			dx := box.X + 4.5 + float32(i)*dotStep
			if dx+3 <= box.X+sideW-1.5 {
				canvas.Rounded(ui.Rect{X: dx, Y: dotY, Width: 3, Height: 3}, 1.5, muted.WithAlpha(alpha))
			}
		}
		if previewH >= 24 {
			navW := max(6, sideW-9)
			canvas.Rounded(ui.Rect{X: box.X + 4.5, Y: dotY + 6.5, Width: navW, Height: 2}, 1, accent.WithAlpha(0.35))
			if previewH >= 30 {
				canvas.Rounded(ui.Rect{X: box.X + 4.5, Y: dotY + 11, Width: navW * 0.75, Height: 2}, 1, muted.WithAlpha(0.28))
			}
		}

		// Paper surface with accent heading rule & prose rules
		paperX := box.X + sideW + 7
		paperW := max(8, box.Width-sideW-13)
		headY := box.Y + min(8, max(4, previewH*0.20))
		canvas.Rounded(ui.Rect{X: paperX, Y: headY, Width: min(paperW*0.58, 52), Height: 2.8}, 1.4, accent)
		if previewH >= 22 {
			canvas.Rounded(ui.Rect{X: paperX, Y: headY + 6.5, Width: paperW * 0.88, Height: 2}, 1, ink.WithAlpha(0.54))
		}
		if previewH >= 28 {
			canvas.Rounded(ui.Rect{X: paperX, Y: headY + 11.5, Width: paperW * 0.72, Height: 2}, 1, muted.WithAlpha(0.42))
		}
		if previewH >= 35 {
			canvas.Rounded(ui.Rect{X: paperX, Y: headY + 16.5, Width: paperW * 0.56, Height: 2}, 1, muted.WithAlpha(0.32))
		}

		// Footer band with theme title & active check
		footer := ui.Rect{X: box.X, Y: box.Y + previewH, Width: box.Width, Height: labelBandH}
		canvas.Fill(footer, bar)
		canvas.Fill(ui.Rect{X: box.X, Y: footer.Y, Width: box.Width, Height: 1}, divider)

		rightPad := float32(6)
		if active {
			badgeSize := min(float32(13), labelBandH-4)
			badge := ui.Rect{
				X:      box.X + box.Width - badgeSize - 6,
				Y:      footer.Y + (labelBandH-badgeSize)/2,
				Width:  badgeSize,
				Height: badgeSize,
			}
			canvas.Rounded(badge, badgeSize/2, accentFill)
			canvas.DrawIcon(icons.Check, badge.Inset(gfx.All(2.2)), ui.RGB(255, 255, 255))
			rightPad = badgeSize + 10
		}

		textColor := ink
		if !enabled {
			textColor = muted.WithAlpha(0.55)
		}
		weight := float32(gfx.WeightMedium)
		if active {
			weight = gfx.WeightSemibold
		}
		fontSize := palette.textSize(11)
		textRect := ui.Rect{
			X:      box.X + 7,
			Y:      footer.Y,
			Width:  max(0, box.Width-7-rightPad),
			Height: labelBandH,
		}
		canvas.Label(ellipsizeWeight(canvas, title, textRect.Width, fontSize, weight), textRect, gfx.TextStyle{
			Size:   fontSize,
			Weight: weight,
			Color:  textColor,
		})
	}
	canvas.Unclip()

	if pressed {
		canvas.Rounded(box, radiusMD, ink.WithAlpha(0.06))
	} else if hovered {
		canvas.Rounded(box, radiusMD, ink.WithAlpha(0.03))
	}

	borderColor, stroke := palette.borderControl, float32(1)
	if active {
		borderColor, stroke = accent, 1.75
	} else if hovered {
		borderColor, stroke = ink.WithAlpha(0.28), 1.2
	}
	canvas.RoundedBorder(box, radiusMD, stroke, borderColor, ui.Color{})

	if !id.IsZero() {
		if enabled && canvas.FocusVisible() == id {
			canvas.RoundedBorder(box.Inset(gfx.All(-2)), radiusMD+2, 1.5, palette.accent, ui.Color{})
		}
		canvas.HitWithOptions(id, box, title, gfx.HitOptions{
			Role:     gfx.RoleButton,
			Hint:     title,
			Disabled: !enabled,
			Selected: active,
		})
		if enabled && canvas.Clicked(id) && onClick != nil {
			onClick()
		}
	}
}

type buttonVariant uint8

const (
	btnGhost buttonVariant = iota
	btnSecondary
	btnPrimary
	btnDanger
	btnDangerSubtle
)

func paintStyledButton(canvas *gfx.Canvas, id gfx.ID, caption, label string, icon gfx.Icon, bounds ui.Rect, variant buttonVariant, active, disabled bool, palette colors, action func()) {
	if label == "" {
		label = caption
	}
	hovered := !disabled && canvas.Hovered() == id
	pressed := !disabled && canvas.Pressed() == id
	var fill, border, foreground ui.Color
	weight := float32(gfx.WeightMedium)
	radius := radiusSM
	switch variant {
	case btnPrimary:
		radius = radiusMD
		weight = gfx.WeightSemibold
		if disabled {
			fill, foreground = palette.well, palette.inkDisabled
		} else {
			fill, foreground = palette.primaryFill, palette.primaryInk
			if hovered || pressed {
				fill = palette.primaryHover
			}
		}
	case btnSecondary:
		radius = radiusMD
		border = palette.borderControl
		if disabled {
			fill, border, foreground = palette.bar, palette.border, palette.inkDisabled
		} else {
			fill, foreground = palette.elevated, palette.ink
			if pressed {
				fill = palette.elevated.Mix(palette.ink, 0.08)
			} else if hovered {
				fill = palette.elevated.Mix(palette.ink, 0.04)
			}
		}
	case btnDanger:
		radius = radiusMD
		weight = gfx.WeightSemibold
		if disabled {
			fill, foreground = palette.well, palette.inkDisabled
		} else {
			fill, foreground = palette.danger, ui.RGB(255, 255, 255)
			if hovered || pressed {
				fill = fill.WithAlpha(0.88)
			}
		}
	case btnDangerSubtle:
		radius = radiusMD
		border = palette.borderControl
		if disabled {
			fill, border, foreground = palette.bar, palette.border, palette.inkDisabled
		} else if hovered || pressed {
			fill, border, foreground = palette.elevated.Mix(palette.danger, 0.14), palette.danger.WithAlpha(0.45), palette.danger
		} else {
			fill, foreground = palette.elevated, palette.danger
		}
	default: // btnGhost
		foreground = palette.inkSecondary
		if disabled {
			foreground = palette.inkDisabled
		} else if active {
			fill, foreground = palette.selected, palette.accent
		} else if pressed {
			fill, foreground = palette.pressed, palette.ink
		} else if hovered {
			fill, foreground = palette.hover, palette.ink
		}
	}
	if border.Alpha > 0 {
		canvas.RoundedBorder(bounds, radius, 1, border, fill)
	} else if fill.Alpha > 0 {
		canvas.Rounded(bounds, radius, fill)
	}
	hasIcon := len(icon.Commands) > 0
	textSize := palette.textSize(12)
	switch {
	case hasIcon && caption != "":
		const iconSize = float32(14)
		textW := canvas.TextWidthWeight(caption, textSize, weight)
		gap := float32(5)
		totalW := min(bounds.Width-12, iconSize+gap+textW)
		startX := bounds.X + (bounds.Width-totalW)/2
		canvas.DrawIcon(icon, ui.Rect{X: startX, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, foreground)
		textRect := ui.Rect{X: startX + iconSize + gap, Y: bounds.Y, Width: max(0, bounds.X+bounds.Width-6-(startX+iconSize+gap)), Height: bounds.Height}
		canvas.Label(ellipsizeWeight(canvas, caption, textRect.Width, textSize, weight), textRect, gfx.TextStyle{Size: textSize, Weight: weight, Color: foreground})
	case hasIcon:
		const iconSize = float32(15)
		canvas.DrawIcon(icon, ui.Rect{X: bounds.X + (bounds.Width-iconSize)/2, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, foreground)
	default:
		canvas.LabelCenter(ellipsizeWeight(canvas, caption, bounds.Width-10, textSize, weight), bounds, gfx.TextStyle{Size: textSize, Weight: weight, Color: foreground})
	}
	if !disabled && canvas.FocusVisible() == id {
		ring := palette.accent
		if variant == btnPrimary || variant == btnDanger {
			canvas.RoundedBorder(bounds.Inset(gfx.All(-2)), radius+2, 1.5, ring, ui.Color{})
		} else {
			canvas.RoundedBorder(bounds, radius, 1.5, ring, ui.Color{})
		}
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Disabled: disabled, Selected: active})
	if !disabled && canvas.Clicked(id) && action != nil {
		action()
	}
}

// paintSoftToggle renders a low-glare toggle pill/chip whose active state uses an opaque
// accent tint instead of a solid Primary block, keeping visual hierarchy subordinate to CTAs.
func paintSoftToggle(canvas *gfx.Canvas, id gfx.ID, caption, label string, icon gfx.Icon, bounds ui.Rect, selected, disabled bool, palette colors, action func()) {
	if label == "" {
		label = caption
	}
	hovered := !disabled && canvas.Hovered() == id
	pressed := !disabled && canvas.Pressed() == id
	fill, border, foreground := palette.elevated, palette.borderControl, palette.inkSecondary
	weight := float32(gfx.WeightMedium)
	switch {
	case disabled:
		fill, border, foreground = palette.bar, palette.border, palette.inkDisabled
	case selected:
		fill = palette.elevated.Mix(palette.accent, 0.12)
		border = palette.accent.WithAlpha(0.42)
		foreground = palette.accent
		if hovered || pressed {
			fill = palette.elevated.Mix(palette.accent, 0.18)
		}
	case pressed:
		fill, foreground = palette.elevated.Mix(palette.ink, 0.08), palette.ink
	case hovered:
		fill, foreground = palette.elevated.Mix(palette.ink, 0.04), palette.ink
	}
	canvas.RoundedBorder(bounds, radiusSM, 1, border, fill)
	textSize := palette.textSize(11.5)
	hasIcon := len(icon.Commands) > 0
	if hasIcon && caption != "" {
		const iconSize = float32(12)
		gap := float32(5)
		textW := canvas.TextWidthWeight(caption, textSize, weight)
		totalW := min(max(0, bounds.Width-12), iconSize+gap+textW)
		startX := bounds.X + (bounds.Width-totalW)/2
		canvas.DrawIcon(icon, ui.Rect{X: startX, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, foreground)
		textRect := ui.Rect{X: startX + iconSize + gap, Y: bounds.Y, Width: max(0, bounds.X+bounds.Width-6-(startX+iconSize+gap)), Height: bounds.Height}
		canvas.Label(ellipsizeWeight(canvas, caption, textRect.Width, textSize, weight), textRect, gfx.TextStyle{Size: textSize, Weight: weight, Color: foreground})
	} else {
		canvas.LabelCenter(ellipsizeWeight(canvas, caption, max(0, bounds.Width-10), textSize, weight), bounds, gfx.TextStyle{Size: textSize, Weight: weight, Color: foreground})
	}
	if !disabled && canvas.FocusVisible() == id {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Disabled: disabled, Selected: selected})
	if !disabled && canvas.Clicked(id) && action != nil {
		action()
	}
}

// paintSegmentedControl draws a clean, borderless-thumb segmented control with zero double-border artifacts.
func paintSegmentedControl(canvas *gfx.Canvas, bounds ui.Rect, current string, options []settingOption, enabled bool, palette colors, apply func(string)) {
	if len(options) == 0 {
		return
	}
	canvas.Rounded(bounds, radiusMD, palette.well)
	const pad = float32(2)
	innerW := max(0, bounds.Width-2*pad)
	count := float32(len(options))
	for index, option := range options {
		x0 := bounds.X + pad + float32(math.Round(float64(float32(index)*innerW/count)))
		x1 := bounds.X + pad + float32(math.Round(float64(float32(index+1)*innerW/count)))
		rect := ui.Rect{X: x0, Y: bounds.Y + pad, Width: max(0, x1-x0), Height: max(0, bounds.Height-2*pad)}
		label := option.label
		if label == "" {
			label = option.caption
		}
		active := current == option.value
		color, weight := palette.inkSecondary, float32(gfx.WeightMedium)
		if active {
			canvas.Elevate(rect, radiusSM, gfx.ShadowXS)
			canvas.Rounded(rect, radiusSM, palette.elevated)
			color, weight = palette.ink, gfx.WeightSemibold
		} else if enabled && canvas.Hovered() == option.id {
			canvas.Rounded(rect, radiusSM, palette.hover)
			color = palette.ink
		}
		if !enabled {
			color = palette.inkDisabled
		}
		size := palette.textSize(12)
		canvas.LabelCenter(ellipsizeWeight(canvas, option.caption, rect.Width-8, size, weight), rect, gfx.TextStyle{Size: size, Weight: weight, Color: color})
		if enabled && canvas.FocusVisible() == option.id {
			canvas.RoundedBorder(rect, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.HitWithOptions(option.id, rect, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Disabled: !enabled, Selected: active})
		if enabled && canvas.Clicked(option.id) && apply != nil {
			apply(option.value)
		}
	}
}

// paintSwitchControl draws Viva's animated switch using calibrated preset dimensions and soft Warm Ink tracks.
func paintSwitchControl(canvas *gfx.Canvas, theme ui.Theme, id gfx.ID, hitBounds ui.Rect, label string, checked, enabled bool, palette colors) bool {
	switchTheme := theme
	switchTheme.Input = palette.switchOff
	switchTheme.Primary = palette.switchOn
	switchTheme.PrimaryForeground = ui.RGB(255, 255, 255)
	switchTheme.Border = palette.border
	w, h := components.SwitchExtent(switchTheme, false)
	track := ui.Rect{
		X:      hitBounds.X + hitBounds.Width - w,
		Y:      hitBounds.Y + (hitBounds.Height-h)/2,
		Width:  w,
		Height: h,
	}
	toggle := components.BeginSwitch(canvas, switchTheme, id, track, checked).
		ThumbColor(ui.RGB(255, 255, 255)).
		HitBounds(hitBounds).
		Label(label)
	if !enabled {
		toggle = toggle.Disabled()
	}
	return toggle.Paint().Clicked()
}

// paintModalSurface draws a unified scrim, elevated dialog card, and subtle crisp border.
func paintModalSurface(canvas *gfx.Canvas, palette colors, viewport ui.Rect, backdropID gfx.ID, dismissLabel string, canDismiss bool, width, height float32, surface ui.Color) (ui.Rect, bool) {
	canvas.Fill(viewport, palette.backdrop)
	dismissed := false
	if !backdropID.IsZero() {
		canvas.HitWithOptions(backdropID, viewport, dismissLabel, gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
		if canDismiss && canvas.Clicked(backdropID) {
			dismissed = true
		}
	}
	box := ui.Rect{X: viewport.X + (viewport.Width-width)/2, Y: viewport.Y + (viewport.Height-height)/2, Width: width, Height: height}
	canvas.Elevate(box, radiusLG, gfx.ShadowLG)
	canvas.Rounded(box, radiusLG, surface)
	canvas.RoundedBorder(box, radiusLG, 1, palette.borderControl, ui.Color{})
	canvas.Block(box)
	return box, dismissed
}

// paintPopoverSurface draws a unified elevated floating panel.
func paintPopoverSurface(canvas *gfx.Canvas, palette colors, box ui.Rect) {
	canvas.Elevate(box, radiusCard, gfx.ShadowMD)
	canvas.RoundedBorder(box, radiusCard, 1, palette.borderControl, palette.elevated)
	canvas.Block(box)
}

// paintCheckboxVisual draws a crisp 16x16 rounded square vector checkbox.
func paintCheckboxVisual(canvas *gfx.Canvas, box ui.Rect, checked, disabled bool, palette colors) {
	if checked {
		fill := palette.accent
		if disabled {
			fill = palette.inkDisabled
		}
		canvas.Rounded(box, 4, fill)
		check := box.Inset(gfx.All(2.5))
		canvas.DrawIcon(icons.Check, check, ui.RGB(255, 255, 255))
		return
	}
	border := palette.borderControl
	if disabled {
		border = palette.inkDisabled
	}
	canvas.RoundedBorder(box, 4, 1.2, border, palette.elevated)
}

// paintCheckbox draws an interactive vector checkbox and returns true when clicked.
func paintCheckbox(canvas *gfx.Canvas, id gfx.ID, box ui.Rect, label string, checked, disabled bool, palette colors) bool {
	paintCheckboxVisual(canvas, box, checked, disabled, palette)
	if !disabled && canvas.FocusVisible() == id {
		canvas.RoundedBorder(box.Inset(gfx.All(-2)), 6, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, box, label, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: checked, Disabled: disabled})
	return !disabled && canvas.Clicked(id)
}
func formatByteSize(bytes int64) string {
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
