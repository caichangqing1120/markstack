package main

import (
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

// Usage is scoped to the current window's Frequent group.
func (chrome *chromePopoverState) noteCommand(id commandID) {
	if chrome.view.CommandUses == nil {
		chrome.view.CommandUses = make(map[commandID]int)
	}
	chrome.view.CommandUses[id]++
}

func (chrome *chromePopoverState) prioritizeFrequent(entries []paletteEntry) []paletteEntry {
	if len(chrome.view.CommandUses) == 0 {
		return entries
	}
	var frequent []paletteEntry
	for _, entry := range entries {
		if chrome.view.CommandUses[entry.command] >= 2 {
			frequent = append(frequent, entry)
		}
	}
	if len(frequent) == 0 {
		return entries
	}
	slices.SortStableFunc(frequent, func(a, b paletteEntry) int {
		return chrome.view.CommandUses[b.command] - chrome.view.CommandUses[a.command]
	})
	frequent = frequent[:min(4, len(frequent))]
	selected := make(map[commandID]bool, len(frequent))
	for i := range frequent {
		frequent[i].frequent = true
		selected[frequent[i].command] = true
	}
	for _, entry := range entries {
		if !selected[entry.command] {
			frequent = append(frequent, entry)
		}
	}
	return frequent
}

// Use the same ordered, case-insensitive rune match as paletteScore, with
// byte positions for Viva. Draw one intact label for kerning, CJK and RTL.
func paintPaletteMatch(c *gfx.Canvas, query string, accent ui.Color, value string, r ui.Rect, style gfx.TextStyle) {
	if query != "" {
		rest := query
		var spans []gfx.TextSpan
		for pos, char := range value {
			want, size := utf8.DecodeRuneInString(rest)
			if unicode.ToLower(char) != want {
				continue
			}
			spans = c.TextSelectionStyle(spans, value, style, pos, pos+utf8.RuneLen(char))
			rest = rest[size:]
			if rest == "" {
				for _, span := range spans {
					c.Rounded(ui.Rect{X: r.X + span.X, Y: r.Y + (r.Height-style.Size-6)/2, Width: span.Width, Height: style.Size + 6}, 2, accent.WithAlpha(.16))
				}
				break
			}
		}
	}
	c.Label(value, r, style)
}

// The title bar is a native window drag region. Track coordinates without a
// clickable child or a new tab stop over the title.
type titleHover struct {
	value   string
	inside  bool
	started bool
	since   time.Duration
}

func (h *titleHover) update(event gfx.PointerEvent, rect ui.Rect) bool {
	inside := event.Kind == gfx.PointerMove && h.value != "" && contains(rect, ui.Point{X: event.X, Y: event.Y})
	if h.inside == inside {
		return false
	}
	h.inside, h.started = inside, false
	return true
}

func (h *titleHover) paint(c *gfx.Canvas, theme ui.Theme, viewport, anchor ui.Rect) bool {
	if !h.inside || h.value == "" || anchor.Width <= 0 {
		h.inside, h.started = false, false
		return false
	}
	if !h.started {
		h.since, h.started = c.Now(), true
	}
	if wait := 420*time.Millisecond - (c.Now() - h.since); wait > 0 {
		c.RequestFrameIn(wait)
		return false
	}
	components.BeginTooltip(c, theme, viewport, anchor, chromeTooltipOptions).Paint(h.value)
	return true
}

var chromeTooltipOptions = components.TooltipOptions{
	Layer:    layerTooltip,
	MaxWidth: 360,
	SideOf: func(id gfx.ID) components.TooltipSide {
		switch id {
		case rootSelectID:
			return components.TooltipRight
		case fileNewID, folderNewID, refreshID:
			return components.TooltipTop
		}
		return components.TooltipBottom
	},
}

func syncQuietChromeForTyping(state *model, canvas *gfx.Canvas) {
	if _, clickPass := canvas.ClickTarget(); clickPass {
		return
	}
	if state.preferences.DisableQuietChrome || hasBlockingOverlay(state) || state.mode == readMode {
		state.chrome.view.QuietChrome = false
		state.chrome.view.LastChromeWake = time.Time{}
		return
	}
	wokeThisFrame := !state.chrome.view.LastChromeWake.IsZero()
	state.chrome.view.LastChromeWake = time.Time{}
	if wokeThisFrame {
		return
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() || (!canvas.Focused().IsZero() && !isDocumentEditorTarget(canvas.Focused())) {
		state.chrome.view.QuietChrome = false
		return
	}
	if canvas.Focused().IsZero() {
		return
	}
	if current.Dirty() && state.stats.lines > 0 && state.chrome.view.TabLastActive == state.session.Active {
		if committed := current.CommittedText(); committed != state.stats.source {
			state.chrome.view.QuietChrome = true
		}
	}
}

func quietChromePalette(state *model, palette colors) colors {
	if state.preferences.DisableQuietChrome || !state.chrome.view.QuietChrome || hasBlockingOverlay(state) || state.mode == readMode {
		return palette
	}
	bg := palette.background
	soft := palette
	soft.ink = bg.Mix(palette.ink, 0.38)
	soft.inkSecondary = bg.Mix(palette.inkSecondary, 0.38)
	soft.muted = bg.Mix(palette.muted, 0.38)
	soft.inkDisabled = bg.Mix(palette.inkDisabled, 0.38)
	soft.accent = bg.Mix(palette.accent, 0.42)
	soft.success = bg.Mix(palette.success, 0.42)
	soft.warning = bg.Mix(palette.warning, 0.42)
	soft.border = bg.Mix(palette.border, 0.55)
	soft.selected = bg.Mix(palette.selected, 0.45)
	return soft
}

func currentDocumentScrollTop(state *model) float32 {
	current := state.session.Current()
	if current == nil {
		return 0
	}
	if current.Kind == workspace.RichHTMLKind && state.mode != editMode {
		return max(0, state.html.scroll)
	}
	switch state.mode {
	case editMode:
		return max(0, state.source.ScrollY())
	case splitMode:
		return max(0, max(state.source.ScrollY(), state.previewScroll))
	default:
		return max(0, state.previewScroll)
	}
}

func currentReadingProgress(state *model) float32 {
	current := state.session.Current()
	if current == nil {
		return 0
	}
	if current.Kind == workspace.RichHTMLKind && state.mode != editMode {
		maxScroll := max(0, state.html.height-state.html.rect.Height)
		if maxScroll <= 1 {
			return 0
		}
		return min(1, max(0, state.html.scroll/maxScroll))
	}
	if state.mode == editMode {
		maxScroll := state.source.MaxScrollY()
		if maxScroll <= 1 {
			return 0
		}
		return min(1, max(0, state.source.ScrollY()/maxScroll))
	}
	_, maximum := state.previewLimits(state.previewRect)
	if maximum <= 1 {
		return 0
	}
	return min(1, max(0, state.previewScroll/maximum))
}
