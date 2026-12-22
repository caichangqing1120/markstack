package main

import (
	"math"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/themepack"
)

const (
	radiusSM         = float32(6)
	radiusMD         = float32(8)
	radiusCard       = float32(12)
	radiusLG         = float32(12)
	radiusPill       = float32(999)
	iconSizeSM       = float32(14)
	iconSizeMD       = float32(18)
	sidebarRowHeight = float32(30)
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
	switchOn      ui.Color // Semantic switch ON track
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

var builtinThemeFamilies = themepack.BuiltinFamilies()

func hexRGB(hex uint32) ui.Color {
	return ui.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
}

// effectiveDarkMode resolves whether the workbench should render in Dark mode,
// honoring Preferences.AppearanceMode ("light", "dark", "system", or "" fallback to state.dark).
func effectiveDarkMode(state *model) bool {
	if state == nil {
		return false
	}
	switch state.preferences.AppearanceMode {
	case "light":
		return false
	case "dark":
		return true
	case "system":
		switch vivaapp.SystemAppearance() {
		case vivaapp.AppearanceDark:
			return true
		case vivaapp.AppearanceLight:
			return false
		default:
			return state.dark
		}
	default:
		return state.dark
	}
}

func workbenchPaletteForSpec(spec themepack.Family, dark bool) colors {
	v := spec.Variant(dark)
	paper := hexRGB(v.Paper)
	sidebar := hexRGB(v.Sidebar)
	bar := hexRGB(v.Bar)
	elevated := hexRGB(v.Elevated)
	well := hexRGB(v.Well)
	ink := hexRGB(v.Ink)
	inkSecondary := hexRGB(v.InkSecondary)
	muted := hexRGB(v.Muted)
	accent := hexRGB(v.Accent)
	accentFill := hexRGB(v.AccentFill)

	if dark {
		return colors{
			background:    paper,
			sidebar:       sidebar,
			bar:           bar,
			elevated:      elevated,
			well:          well,
			hover:         ink.WithAlpha(0.068),
			pressed:       ink.WithAlpha(0.112),
			selected:      accent.WithAlpha(0.20),
			accent:        accent,
			accentFill:    accentFill,
			accentHover:   accentFill.Mix(ui.RGB(255, 255, 255), 0.12),
			accentInk:     ui.RGB(255, 255, 255),
			navSelected:   ink.WithAlpha(0.085),
			primaryFill:   ink,
			primaryHover:  ink.Mix(paper, 0.12),
			primaryInk:    paper.Mix(ui.RGB(12, 14, 18), 0.35),
			switchOn:      accentFill,
			ink:           ink,
			inkSecondary:  inkSecondary,
			muted:         muted,
			inkDisabled:   muted.Mix(paper, 0.48),
			border:        ink.WithAlpha(0.085),
			borderControl: ink.WithAlpha(0.15),
			switchOff:     ink.WithAlpha(0.17),
			backdrop:      ui.RGBA(5, 7, 10, 0.52),
			scrollbar:     ink.WithAlpha(0.20),
			scrollbarHot:  ink.WithAlpha(0.40),
			success:       ui.RGB(74, 222, 128),
			successBg:     ui.RGBA(74, 222, 128, 0.14),
			warning:       ui.RGB(251, 191, 36),
			warningBg:     ui.RGBA(251, 191, 36, 0.14),
			danger:        ui.RGB(248, 113, 113),
			dangerBg:      ui.RGBA(248, 113, 113, 0.15),
		}
	}

	return colors{
		background:    paper,
		sidebar:       sidebar,
		bar:           bar,
		elevated:      elevated,
		well:          well,
		hover:         ink.WithAlpha(0.048),
		pressed:       ink.WithAlpha(0.085),
		selected:      accent.WithAlpha(0.13),
		accent:        accent,
		accentFill:    accentFill,
		accentHover:   accentFill.Mix(ui.RGB(0, 0, 0), 0.12),
		accentInk:     ui.RGB(255, 255, 255),
		navSelected:   sidebar.Mix(ink, 0.065),
		primaryFill:   ink,
		primaryHover:  ink.Mix(ui.RGB(255, 255, 255), 0.12),
		primaryInk:    ui.RGB(255, 255, 255),
		switchOn:      accentFill,
		ink:           ink,
		inkSecondary:  inkSecondary,
		muted:         muted,
		inkDisabled:   muted.Mix(paper, 0.50),
		border:        ink.WithAlpha(0.08),
		borderControl: ink.WithAlpha(0.145),
		switchOff:     ink.WithAlpha(0.165),
		backdrop:      ui.RGBA(12, 14, 18, 0.34),
		scrollbar:     ink.WithAlpha(0.18),
		scrollbarHot:  ink.WithAlpha(0.36),
		success:       ui.RGB(21, 128, 61),
		successBg:     ui.RGB(236, 253, 243),
		warning:       ui.RGB(180, 83, 9),
		warningBg:     ui.RGB(255, 251, 235),
		danger:        ui.RGB(220, 38, 38),
		dangerBg:      ui.RGB(254, 242, 242),
	}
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
	dark := effectiveDarkMode(state)
	theme := ui.LightTheme()
	if dark {
		theme = ui.DarkTheme()
	}
	spec, _ := themepack.LookupFamily(state.preferences.ReadingTheme)
	palette := workbenchPaletteForSpec(spec, dark)
	if pack, ok := themepack.Find(state.chrome.workspaceThemes(state.session.Root, state.settingsStore), state.preferences.ReadingTheme); ok {
		palette = applyCustomWorkbenchPaletteForPack(pack, dark, palette)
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
	palette.uiScale = state.preferences.UISize(1)
	theme.Metrics.FontSizeM = state.preferences.UISize(14)
	return theme, palette
}

func kbdMetrics(compact bool, palette colors) (height, fontSize, padX float32) {
	height = 19
	padX = 12
	if compact {
		height = 17.5
		padX = 10
	}
	fontSize = palette.textSize(10.5)
	return height, fontSize, padX
}

// kbdWidth measures the horizontal width of a tactile keycap pill for label (0 when empty).
func kbdWidth(canvas *gfx.Canvas, label string, compact bool, palette colors) float32 {
	if strings.TrimSpace(label) == "" {
		return 0
	}
	height, fontSize, padX := kbdMetrics(compact, palette)
	textW := float32(len(label)) * fontSize * 0.62
	if canvas != nil {
		textW = canvas.TextWidthWeight(label, fontSize, gfx.WeightMedium)
	}
	return max(height, float32(math.Ceil(float64(textW+padX))))
}

// paintKbd renders a tactile rounded 4.5px keycap pill with a 1px borderControl outline,
// subtle well/bar fill, and crisp 10.5px medium shortcut label.
func paintKbd(canvas *gfx.Canvas, label string, rect ui.Rect, compact, active bool, palette colors) {
	if canvas == nil || strings.TrimSpace(label) == "" || rect.Width <= 0 || rect.Height <= 0 {
		return
	}
	_, fontSize, _ := kbdMetrics(compact, palette)
	fill := palette.well.Mix(palette.bar, 0.45)
	border := palette.borderControl
	fg := palette.inkSecondary
	if active {
		fill = palette.elevated.Mix(palette.accent, 0.14)
		border = palette.accent.WithAlpha(0.38)
		fg = palette.accent
	}
	canvas.RoundedBorder(rect, 4.5, 1, border, fill)
	canvas.LabelCenter(label, rect, gfx.TextStyle{
		Size:   fontSize,
		Weight: gfx.WeightMedium,
		Color:  fg,
	})
}

// paintKbdRight right-aligns a tactile keycap pill at rightX, vertically centered on centerY,
// and returns the painted pill width (0 when label is empty).
func paintKbdRight(canvas *gfx.Canvas, label string, rightX, centerY float32, compact, active bool, palette colors) float32 {
	w := kbdWidth(canvas, label, compact, palette)
	if w <= 0 {
		return 0
	}
	h, _, _ := kbdMetrics(compact, palette)
	rect := ui.Rect{
		X:      rightX - w,
		Y:      centerY - h/2,
		Width:  w,
		Height: h,
	}
	paintKbd(canvas, label, rect, compact, active, palette)
	return w
}
