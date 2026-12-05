package main

import (
	"fmt"
	"strings"

	"markstack/internal/workspace"
)

type paletteMode uint8

const (
	paletteModeDefault paletteMode = iota
	paletteModeFiles
	paletteModeCommands
	paletteModeHeadings
)

func parsePaletteQuery(raw string) (paletteMode, string) {
	trimmed := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(trimmed, ">"):
		return paletteModeCommands, strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
	case strings.HasPrefix(trimmed, "#"):
		return paletteModeHeadings, strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
	default:
		return paletteModeDefault, raw
	}
}

func (state *model) paletteHeadingEntries() []paletteEntry {
	cur := state.session.Current()
	if cur == nil {
		return nil
	}
	if len(state.outlines) == 0 && cur.Kind == workspace.MarkdownKind {
		state.outlines = outlineOf(cur.Text())
	}
	entries := make([]paletteEntry, 0, len(state.outlines))
	for index, entry := range state.outlines {
		idx := index
		indent := strings.Repeat("  ", max(0, entry.Level-1))
		label := fmt.Sprintf("%sH%d · %s", indent, entry.Level, entry.Title)
		entries = append(entries, paletteEntry{
			zh:     label,
			en:     label,
			detail: state.local("当前文档标题", "Heading in current note"),
			run: func() {
				state.navigateOutline(idx)
			},
		})
	}
	return entries
}

func (state *model) paletteEntriesForMode(mode paletteMode) []paletteEntry {
	switch mode {
	case paletteModeFiles:
		return state.paletteFiles()
	case paletteModeHeadings:
		return state.paletteHeadingEntries()
	default:
		return state.paletteCommands()
	}
}
