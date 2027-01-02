package main

import (
	"math"
	"unicode"
	"unicode/utf8"
	"weak"

	"github.com/vivaui/viva/gfx"
)

var ellipsizeCache ellipsizeTwoGenCache

func (c *ellipsizeTwoGenCache) get(key ellipsizeCacheKey) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.cur[key]; ok {
		return v, true
	}
	if v, ok := c.prev[key]; ok {
		if c.cur == nil {
			c.cur = make(map[ellipsizeCacheKey]string, 64)
		}
		if len(c.cur) >= ellipsizeCacheMaxEntries {
			c.prev = c.cur
			c.cur = make(map[ellipsizeCacheKey]string, 64)
		}
		c.cur[key] = v
		return v, true
	}
	return "", false
}
func (c *ellipsizeTwoGenCache) put(key ellipsizeCacheKey, result string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur == nil {
		c.cur = make(map[ellipsizeCacheKey]string, 64)
	}
	if len(c.cur) >= ellipsizeCacheMaxEntries {
		c.prev = c.cur
		c.cur = make(map[ellipsizeCacheKey]string, 64)
	}
	c.cur[key] = result
}
func isMonotonicMonoText(value string) bool {
	for _, r := range value {
		if unicode.IsMark(r) ||
			unicode.Is(unicode.Cf, r) ||
			(r >= 0xFE00 && r <= 0xFE0F) ||
			(r >= 0xE0100 && r <= 0xE01EF) {
			return false
		}
	}
	return true
}
func ellipsizeStyleWithMeasure(value string, width float32, style gfx.TextStyle, measure func(string) float32) string {
	if width <= 0 {
		return ""
	}
	if value == "" || measure(value) <= width {
		return value
	}
	if measure("…") > width {
		return "…"
	}
	const ellipsis = "…"
	if style.Mono && isMonotonicMonoText(value) {
		var stackOffsets [256]int
		offsets := stackOffsets[:0]
		for i := range value {
			offsets = append(offsets, i)
		}
		buf := make([]byte, len(value)+len(ellipsis))
		lo, hi, best := 0, len(offsets)-1, 0
		for lo <= hi {
			mid := lo + (hi-lo)/2
			end := offsets[mid]
			n := copy(buf, value[:end])
			n += copy(buf[n:], ellipsis)
			if measure(string(buf[:n])) <= width {
				best = end
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		return value[:best] + ellipsis
	}
	buf := make([]byte, len(value)+len(ellipsis))
	copy(buf, value)
	end := len(value)
	for end > 0 {
		copy(buf[end:], ellipsis)
		candidate := string(buf[:end+len(ellipsis)])
		if measure(candidate) <= width {
			return candidate
		}
		_, runeSize := utf8.DecodeLastRuneInString(value[:end])
		end -= runeSize
	}
	return ellipsis
}
func ellipsizeStyle(canvas *gfx.Canvas, value string, width float32, style gfx.TextStyle) string {
	if width <= 0 {
		return ""
	}
	if value == "" {
		return ""
	}
	ellipsisWidth := canvas.TextWidthStyle("…", style)
	if len(value) <= ellipsizeCacheMaxValue {
		key := ellipsizeCacheKey{
			canvas:         weak.Make(canvas),
			value:          value,
			widthBits:      math.Float32bits(width),
			sizeBits:       math.Float32bits(style.Size),
			weightBits:     math.Float32bits(style.Weight),
			italic:         style.Italic,
			tabular:        style.TabularNums,
			face:           style.Face,
			mono:           style.Mono,
			monoFace:       style.MonoFace,
			direction:      style.Direction,
			fontGeneration: canvas.FontGeneration(),
			pixelScaleBits: math.Float32bits(canvas.PixelScale()),
			snapScaleBits:  math.Float32bits(canvas.SnapScale()),
			ellipsisWBits:  math.Float32bits(ellipsisWidth),
		}
		if cached, ok := ellipsizeCache.get(key); ok {
			return cached
		}
		result := ellipsizeStyleWithMeasure(value, width, style, func(s string) float32 {
			if s == "…" {
				return ellipsisWidth
			}
			return canvas.TextWidthStyle(s, style)
		})
		ellipsizeCache.put(key, result)
		return result
	}
	return ellipsizeStyleWithMeasure(value, width, style, func(s string) float32 {
		if s == "…" {
			return ellipsisWidth
		}
		return canvas.TextWidthStyle(s, style)
	})
}
