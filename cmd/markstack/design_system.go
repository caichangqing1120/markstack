package main

import (
	"fmt"
	"math"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
)

const (
	radiusSM   = float32(6)
	radiusMD   = float32(8)
	radiusCard = float32(12)
	radiusLG   = float32(12)
	radiusPill = float32(999)
)

type colors struct {
	// Core surfaces & ink (backward-compatible fields synchronized with Warm Ink tokens)
	background ui.Color // Primary document canvas
	sidebar    ui.Color // Window chrome & sidebars
	bar        ui.Color // Subtle surface (settings canvas, inactive tab strip, recessed bars)
	selected   ui.Color // Soft brand selection surface
	border     ui.Color // Hairline structural divider
	ink        ui.Color // Primary ink
	muted      ui.Color // Muted ink (metadata, placeholders, hints)
	accent     ui.Color // Brand accent for icons, text, rings
	uiScale    float32

	// Warm Ink semantic tokens
	elevated      ui.Color // Cards, popovers, dialogs, active tabs & segmented thumbs
	well          ui.Color // Segmented tracks, progress wells, subtle pills
	hover         ui.Color // Neutral soft hover tint (replaces harsh blue hover)
	pressed       ui.Color // Neutral press tint
	accentFill    ui.Color // Solid brand accent fill (badges, focus highlights)
	accentHover   ui.Color // Solid brand accent hover fill
	accentInk     ui.Color // Foreground on solid accent fill
	navSelected   ui.Color // Calm neutral active pill for navigation sidebars
	primaryFill   ui.Color // Editorial ink primary button fill
	primaryHover  ui.Color // Editorial ink primary button hover fill
	primaryInk    ui.Color // Foreground on primary CTA fill
	switchOn      ui.Color // Semantic emerald switch ON track
	inkSecondary  ui.Color // Secondary labels, chrome icons, subtitles
	inkDisabled   ui.Color // Disabled icons & text
	borderControl ui.Color // Control outline (inputs, secondary buttons, floating surfaces)
	switchOff     ui.Color // Soft neutral switch OFF track
	backdrop      ui.Color // Unified modal scrim
	scrollbar     ui.Color // Subtle translucent scrollbar thumb
	scrollbarHot  ui.Color // Hovered/active scrollbar thumb

	// Status semantics
	success   ui.Color
	successBg ui.Color
	warning   ui.Color
	warningBg ui.Color
	danger    ui.Color
	dangerBg  ui.Color
}

func (palette colors) textSize(size float32) float32 {
	if palette.uiScale == 0 {
		return size
	}
	return size * palette.uiScale
}

func (palette colors) scaled(size float32) float32 {
	if palette.uiScale == 0 {
		return size
	}
	return float32(math.Round(float64(size * palette.uiScale)))
}

func (state *model) look() (ui.Theme, colors) {
	theme := ui.LightTheme()
	palette := colors{
		background:    ui.RGB(255, 255, 255),
		sidebar:       ui.RGB(243, 244, 246),
		bar:           ui.RGB(248, 249, 250),
		elevated:      ui.RGB(255, 255, 255),
		well:          ui.RGB(235, 236, 240),
		hover:         ui.RGBA(17, 24, 39, 0.045),
		pressed:       ui.RGBA(17, 24, 39, 0.08),
		selected:      ui.RGBA(47, 107, 235, 0.10),
		accent:        ui.RGB(47, 107, 235),
		accentFill:    ui.RGB(47, 107, 235),
		accentHover:   ui.RGB(37, 92, 214),
		accentInk:     ui.RGB(255, 255, 255),
		navSelected:   ui.RGB(230, 232, 237),
		primaryFill:   ui.RGB(24, 25, 28),
		primaryHover:  ui.RGB(46, 48, 54),
		primaryInk:    ui.RGB(255, 255, 255),
		switchOn:      ui.RGB(47, 107, 235),
		ink:           ui.RGB(24, 25, 28),
		inkSecondary:  ui.RGB(82, 86, 94),
		muted:         ui.RGB(130, 134, 144),
		inkDisabled:   ui.RGB(182, 186, 194),
		border:        ui.RGBA(17, 24, 39, 0.075),
		borderControl: ui.RGBA(17, 24, 39, 0.135),
		switchOff:     ui.RGBA(17, 24, 39, 0.16),
		backdrop:      ui.RGBA(12, 14, 18, 0.34),
		scrollbar:     ui.RGBA(17, 24, 39, 0.18),
		scrollbarHot:  ui.RGBA(17, 24, 39, 0.36),
		success:       ui.RGB(21, 128, 61),
		successBg:     ui.RGB(236, 253, 243),
		warning:       ui.RGB(180, 83, 9),
		warningBg:     ui.RGB(255, 251, 235),
		danger:        ui.RGB(220, 38, 38),
		dangerBg:      ui.RGB(254, 242, 242),
	}
	if state.dark {
		theme = ui.DarkTheme()
		palette = colors{
			background:    ui.RGB(32, 33, 37),
			sidebar:       ui.RGB(25, 26, 30),
			bar:           ui.RGB(29, 30, 34),
			elevated:      ui.RGB(38, 40, 45),
			well:          ui.RGB(23, 24, 28),
			hover:         ui.RGBA(255, 255, 255, 0.065),
			pressed:       ui.RGBA(255, 255, 255, 0.105),
			selected:      ui.RGBA(91, 155, 255, 0.15),
			accent:        ui.RGB(108, 168, 255),
			accentFill:    ui.RGB(59, 130, 246),
			accentHover:   ui.RGB(79, 146, 250),
			accentInk:     ui.RGB(255, 255, 255),
			navSelected:   ui.RGBA(255, 255, 255, 0.08),
			primaryFill:   ui.RGB(238, 240, 244),
			primaryHover:  ui.RGB(218, 220, 226),
			primaryInk:    ui.RGB(20, 21, 24),
			switchOn:      ui.RGB(79, 140, 255),
			ink:           ui.RGB(232, 233, 237),
			inkSecondary:  ui.RGB(168, 172, 182),
			muted:         ui.RGB(120, 125, 136),
			inkDisabled:   ui.RGB(84, 88, 98),
			border:        ui.RGBA(255, 255, 255, 0.08),
			borderControl: ui.RGBA(255, 255, 255, 0.14),
			switchOff:     ui.RGBA(255, 255, 255, 0.16),
			backdrop:      ui.RGBA(5, 7, 10, 0.52),
			scrollbar:     ui.RGBA(255, 255, 255, 0.20),
			scrollbarHot:  ui.RGBA(255, 255, 255, 0.40),
			success:       ui.RGB(74, 222, 128),
			successBg:     ui.RGBA(74, 222, 128, 0.14),
			warning:       ui.RGB(251, 191, 36),
			warningBg:     ui.RGBA(251, 191, 36, 0.14),
			danger:        ui.RGB(248, 113, 113),
			dangerBg:      ui.RGBA(248, 113, 113, 0.15),
		}
	}
	if pack, ok := readingThemes[state.preferences.ReadingTheme]; ok {
		chosen := pack[0]
		if state.dark {
			chosen = pack[1]
		}
		paper := ui.RGB(uint8(chosen.paper>>16), uint8(chosen.paper>>8), uint8(chosen.paper))
		palette.sidebar = palette.sidebar.Mix(paper, 0.15)
		palette.bar = palette.bar.Mix(paper, 0.12)
	}
	theme.Background = palette.background
	theme.Foreground = palette.ink
	theme.Card = palette.elevated
	theme.CardForeground = palette.ink
	theme.CardElevated = palette.elevated
	theme.Popover = palette.elevated
	theme.PopoverForeground = palette.ink
	theme.Border = palette.borderControl
	theme.Muted = palette.bar
	theme.MutedForeground = palette.muted
	theme.Hover = palette.hover
	theme.Input = palette.borderControl
	theme.Primary = palette.accentFill
	theme.PrimaryForeground = palette.accentInk
	theme.Accent = palette.selected
	theme.AccentForeground = palette.accent
	theme.Selection = palette.selected
	theme.SelectionForeground = palette.ink
	theme.Ring = palette.accent
	theme.Success = palette.success
	theme.Warning = palette.warning
	theme.Danger = palette.danger
	theme.DangerForeground = palette.accentInk
	theme.TooltipDelay = 420 * time.Millisecond
	palette.uiScale = state.uiSize(1)
	theme.Metrics.FontSizeM = state.uiSize(14)
	return theme, palette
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
