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

// ThemeVariantSpec defines the paired whole-workbench and editorial document palette for either Light or Dark mode.
type ThemeVariantSpec struct {
	Paper        uint32
	Sidebar      uint32
	Bar          uint32
	Elevated     uint32
	Well         uint32
	Ink          uint32
	InkSecondary uint32
	Muted        uint32
	Accent       uint32
	AccentFill   uint32
	QuoteFill    uint32
	QuoteBar     uint32
	TableHeader  uint32
	TableStripe  uint32
	DocBorder    uint32
	CodeFill     uint32
}

// ThemeFamilySpec defines one of MarkStack's 8 built-in paired whole-workbench theme families.
type ThemeFamilySpec struct {
	Key          string
	Zh, En       string
	SubZh, SubEn string
	Light        ThemeVariantSpec
	Dark         ThemeVariantSpec
}

// Variant returns the Light or Dark variant specification for this theme family.
func (spec ThemeFamilySpec) Variant(dark bool) ThemeVariantSpec {
	if dark {
		return spec.Dark
	}
	return spec.Light
}

func hexRGB(hex uint32) ui.Color {
	return ui.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
}

var builtinThemeFamilies = [8]ThemeFamilySpec{
	{
		Key: "paper", Zh: "素纸", En: "Paper", SubZh: "素纸墨色 · 安静写作", SubEn: "Quiet paper & ink",
		Light: ThemeVariantSpec{
			Paper: 0xfdfcf9, Sidebar: 0xf0efeb, Bar: 0xf6f5f1, Elevated: 0xffffff, Well: 0xe7e5de,
			Ink: 0x262521, InkSecondary: 0x53514b, Muted: 0x69665e, Accent: 0x99472e, AccentFill: 0xa84e32,
			QuoteFill: 0xf3f1eb, QuoteBar: 0x8b8171, TableHeader: 0xeeece5, TableStripe: 0xf7f5f0, DocBorder: 0x817b6e, CodeFill: 0xf3f1eb,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x22221f, Sidebar: 0x1b1b18, Bar: 0x1e1e1b, Elevated: 0x2c2c27, Well: 0x161613,
			Ink: 0xeeeae1, InkSecondary: 0xc2bdb2, Muted: 0xa09b90, Accent: 0xedab8c, AccentFill: 0xa84e32,
			QuoteFill: 0x2a2924, QuoteBar: 0x9a9081, TableHeader: 0x2c2b25, TableStripe: 0x26251f, DocBorder: 0x969080, CodeFill: 0x1c1c18,
		},
	},
	{
		Key: "warm", Zh: "宣暖", En: "Warm", SubZh: "温润宣纸 · 久读不倦", SubEn: "Warm rice paper & cinnabar",
		Light: ThemeVariantSpec{
			Paper: 0xfaf6ee, Sidebar: 0xf0eadf, Bar: 0xf5f0e6, Elevated: 0xfdfbf6, Well: 0xe6dfd1,
			Ink: 0x231f1b, InkSecondary: 0x524940, Muted: 0x695e53, Accent: 0xa63c24, AccentFill: 0xb54228,
			QuoteFill: 0xf2ece1, QuoteBar: 0x7d6f60, TableHeader: 0xefe8dc, TableStripe: 0xf5efe5, DocBorder: 0x7c6e5f, CodeFill: 0xf3ede3,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x221f1c, Sidebar: 0x1a1715, Bar: 0x1d1b18, Elevated: 0x2b2723, Well: 0x151311,
			Ink: 0xf0eae1, InkSecondary: 0xc4baac, Muted: 0xa69b8c, Accent: 0xf49d84, AccentFill: 0xb8432a,
			QuoteFill: 0x2b2723, QuoteBar: 0x998c7c, TableHeader: 0x2c2824, TableStripe: 0x26231f, DocBorder: 0x968979, CodeFill: 0x1a1815,
		},
	},
	{
		Key: "mist", Zh: "云雾", En: "Mist", SubZh: "清冽晨雾 · 技术文档", SubEn: "Cool glacier slate & blue",
		Light: ThemeVariantSpec{
			Paper: 0xf8fafd, Sidebar: 0xedf1f7, Bar: 0xf2f6fa, Elevated: 0xffffff, Well: 0xe1e7f0,
			Ink: 0x18202b, InkSecondary: 0x414f61, Muted: 0x576578, Accent: 0x0753ad, AccentFill: 0x0958b8,
			QuoteFill: 0xeff4fa, QuoteBar: 0x67778b, TableHeader: 0xebf0f7, TableStripe: 0xf3f6fb, DocBorder: 0x6e7e92, CodeFill: 0xeff3f8,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x11161f, Sidebar: 0x0c1017, Bar: 0x0e131b, Elevated: 0x18202c, Well: 0x090d13,
			Ink: 0xe6edf5, InkSecondary: 0xb0bccd, Muted: 0x92a1b5, Accent: 0x79b8ff, AccentFill: 0x1f6feb,
			QuoteFill: 0x18202d, QuoteBar: 0x8294ac, TableHeader: 0x1a2331, TableStripe: 0x151c27, DocBorder: 0x7e90a8, CodeFill: 0x151c26,
		},
	},
	{
		Key: "pine", Zh: "松烟", En: "Pine", SubZh: "青瓷松墨 · 沉静专注", SubEn: "Celadon paper & pine ink",
		Light: ThemeVariantSpec{
			Paper: 0xf2f7f4, Sidebar: 0xe6efe9, Bar: 0xecf3ee, Elevated: 0xf9fcfa, Well: 0xdae6de,
			Ink: 0x19251f, InkSecondary: 0x3b4e44, Muted: 0x50665a, Accent: 0x185e46, AccentFill: 0x1b684e,
			QuoteFill: 0xe7f0ea, QuoteBar: 0x627a6d, TableHeader: 0xe4ede7, TableStripe: 0xecf4ef, DocBorder: 0x677f72, CodeFill: 0xeaf2ed,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x17201c, Sidebar: 0x111815, Bar: 0x141c18, Elevated: 0x1f2b26, Well: 0x0e1411,
			Ink: 0xe6f0eb, InkSecondary: 0xb2c4ba, Muted: 0x93a89c, Accent: 0x7ad6b6, AccentFill: 0x1d7557,
			QuoteFill: 0x1e2a25, QuoteBar: 0x839c8e, TableHeader: 0x202d27, TableStripe: 0x1b2520, DocBorder: 0x829a8c, CodeFill: 0x131a17,
		},
	},
	{
		Key: "graphite", Zh: "石墨", En: "Graphite", SubZh: "极简银灰 · 纯粹克制", SubEn: "Monochrome architectural stone",
		Light: ThemeVariantSpec{
			Paper: 0xf4f4f6, Sidebar: 0xe8e8ec, Bar: 0xeeeeef, Elevated: 0xfafafc, Well: 0xdddddf,
			Ink: 0x18181b, InkSecondary: 0x45454e, Muted: 0x5c5c68, Accent: 0x37438a, AccentFill: 0x3d4b99,
			QuoteFill: 0xeaeaee, QuoteBar: 0x6e6e7c, TableHeader: 0xe7e7ec, TableStripe: 0xefeff3, DocBorder: 0x70707e, CodeFill: 0xededf0,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x151518, Sidebar: 0x0f0f12, Bar: 0x121215, Elevated: 0x1e1e23, Well: 0x0c0c0e,
			Ink: 0xebebf0, InkSecondary: 0xb7b7c2, Muted: 0x9898a6, Accent: 0xa6b5ff, AccentFill: 0x4f46e5,
			QuoteFill: 0x1d1d22, QuoteBar: 0x878796, TableHeader: 0x1f1f25, TableStripe: 0x19191e, DocBorder: 0x858594, CodeFill: 0x111114,
		},
	},
	{
		Key: "sakura", Zh: "樱染", En: "Sakura", SubZh: "薄樱和纸 · 柔和雅致", SubEn: "Soft blossom washi & plum",
		Light: ThemeVariantSpec{
			Paper: 0xfcf6f8, Sidebar: 0xf3e9ed, Bar: 0xf8eff2, Elevated: 0xfffdfd, Well: 0xe9dce1,
			Ink: 0x261a1f, InkSecondary: 0x57424b, Muted: 0x6e5560, Accent: 0x9c2b54, AccentFill: 0xad315e,
			QuoteFill: 0xf4eaee, QuoteBar: 0x826873, TableHeader: 0xf1e6eb, TableStripe: 0xf7eef2, DocBorder: 0x806772, CodeFill: 0xf5ecef,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x21191d, Sidebar: 0x191216, Bar: 0x1d1519, Elevated: 0x2a2025, Well: 0x140f12,
			Ink: 0xf3e9ed, InkSecondary: 0xc8b5bd, Muted: 0xaa949e, Accent: 0xf89cc1, AccentFill: 0xb83566,
			QuoteFill: 0x2a2025, QuoteBar: 0x9b838e, TableHeader: 0x2c2227, TableStripe: 0x251c21, DocBorder: 0x99818c, CodeFill: 0x191316,
		},
	},
	{
		Key: "amber", Zh: "琥珀", En: "Amber", SubZh: "古籍羊皮 · 书斋暖光", SubEn: "Classic vellum & burnt sienna",
		Light: ThemeVariantSpec{
			Paper: 0xf8f0df, Sidebar: 0xeee3cc, Bar: 0xf3e9d5, Elevated: 0xfcf7ec, Well: 0xe4d6ba,
			Ink: 0x2a1e13, InkSecondary: 0x564230, Muted: 0x6b533e, Accent: 0x8c3c12, AccentFill: 0x9e4516,
			QuoteFill: 0xefe4ce, QuoteBar: 0x82684c, TableHeader: 0xede1c9, TableStripe: 0xf3ead7, DocBorder: 0x80674c, CodeFill: 0xf2e8d4,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x241d16, Sidebar: 0x1b1510, Bar: 0x1f1913, Elevated: 0x2e251d, Well: 0x16110d,
			Ink: 0xf4e8d5, InkSecondary: 0xcab8a0, Muted: 0xac987e, Accent: 0xf8bc7c, AccentFill: 0xb45309,
			QuoteFill: 0x2d241c, QuoteBar: 0x9e886d, TableHeader: 0x30261e, TableStripe: 0x282019, DocBorder: 0x9c866b, CodeFill: 0x1c1611,
		},
	},
	{
		Key: "nord", Zh: "北境", En: "Nord", SubZh: "极地冰川 · 冷静平衡", SubEn: "Arctic frost & polar night",
		Light: ThemeVariantSpec{
			Paper: 0xeceff4, Sidebar: 0xe1e6ef, Bar: 0xe6ebf3, Elevated: 0xf5f7fb, Well: 0xd5dde9,
			Ink: 0x222731, InkSecondary: 0x3f4859, Muted: 0x515c70, Accent: 0x1f4d70, AccentFill: 0x265b82,
			QuoteFill: 0xe2e8f0, QuoteBar: 0x627188, TableHeader: 0xdfe5ee, TableStripe: 0xe7ecf3, DocBorder: 0x66758c, CodeFill: 0xe5eaf2,
		},
		Dark: ThemeVariantSpec{
			Paper: 0x282e39, Sidebar: 0x20252e, Bar: 0x232933, Elevated: 0x323947, Well: 0x1b1f27,
			Ink: 0xeceff4, InkSecondary: 0xc3ccd9, Muted: 0xa2afc2, Accent: 0x8fd4e4, AccentFill: 0x2b6cb0,
			QuoteFill: 0x313846, QuoteBar: 0x94a3b8, TableHeader: 0x343c4b, TableStripe: 0x2d3440, DocBorder: 0x95a4ba, CodeFill: 0x212630,
		},
	},
}

// canonicalThemeKey maps empty or legacy theme names onto the 8 built-in theme family keys,
// preserving custom:<slug> keys unchanged.
func canonicalThemeKey(key string) string {
	switch strings.TrimSpace(key) {
	case "", "standard", "paper":
		return "paper"
	case "soft", "warm":
		return "warm"
	case "github", "mist":
		return "mist"
	case "parchment", "academic", "amber":
		return "amber"
	case "pine", "graphite", "sakura", "nord":
		return strings.TrimSpace(key)
	default:
		if strings.HasPrefix(key, "custom:") {
			return key
		}
		return "paper"
	}
}

func lookupThemeFamily(key string) (ThemeFamilySpec, bool) {
	canonical := canonicalThemeKey(key)
	for _, spec := range builtinThemeFamilies {
		if spec.Key == canonical {
			return spec, true
		}
	}
	return builtinThemeFamilies[0], false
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

func workbenchPaletteForSpec(spec ThemeFamilySpec, dark bool) colors {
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
	spec, _ := lookupThemeFamily(state.preferences.ReadingTheme)
	palette := workbenchPaletteForSpec(spec, dark)
	if pack, ok := themepack.Find(state.workspaceCustomThemes(), state.preferences.ReadingTheme); ok {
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
	palette.uiScale = state.uiSize(1)
	theme.Metrics.FontSizeM = state.uiSize(14)
	return theme, palette
}

// displayDocumentTitle strips trailing .md or .markdown extensions case-insensitively
// when !showExt and the remaining base filename is non-empty.
func displayDocumentTitle(title string, showExt bool) string {
	if showExt || title == "" {
		return title
	}
	for _, ext := range []string{".markdown", ".md"} {
		if len(title) > len(ext) && strings.EqualFold(title[len(title)-len(ext):], ext) {
			trimmed := title[:len(title)-len(ext)]
			base := trimmed
			if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
				base = base[idx+1:]
			}
			if strings.TrimSpace(base) != "" {
				return trimmed
			}
		}
	}
	return title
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
