package main

import (
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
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
