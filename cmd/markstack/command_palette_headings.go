package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/icons"
	"markstack/internal/markdownview"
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
	case strings.HasPrefix(trimmed, "@"):
		return paletteModeFiles, strings.TrimSpace(strings.TrimPrefix(trimmed, "@"))
	default:
		return paletteModeDefault, raw
	}
}

func paletteHeadingIcon(level int) gfx.Icon {
	switch level {
	case 1:
		return icons.Heading1
	case 2:
		return icons.Heading2
	case 3:
		return icons.Heading3
	default:
		return icons.Heading
	}
}

func (state *model) paletteHeadingEntries() []paletteEntry {
	cur := state.session.Current()
	if cur == nil {
		return nil
	}
	source := cur.Text()
	if len(state.outlines) == 0 && cur.Kind == workspace.MarkdownKind {
		state.outlines = markdownview.OutlineOf(source)
	}
	entries := make([]paletteEntry, 0, len(state.outlines))
	for index, entry := range state.outlines {
		idx := index
		offset := max(0, min(entry.Start, len(source)))
		lineNo := strings.Count(source[:offset], "\n") + 1
		entries = append(entries, paletteEntry{
			zh:       entry.Title,
			en:       entry.Title,
			badge:    fmt.Sprintf("H%d", entry.Level),
			indent:   max(0, entry.Level-1),
			shortcut: fmt.Sprintf("L%d", lineNo),
			category: paletteCatOutline,
			icon:     paletteHeadingIcon(entry.Level),
			run: func() {
				state.navigateOutline(idx)
			},
		})
	}
	return entries
}

func (state *model) paletteEntriesForMode(mode paletteMode) []paletteEntry {
	var entries []paletteEntry
	switch mode {
	case paletteModeFiles:
		return state.paletteCtrl().files()
	case paletteModeHeadings:
		return state.paletteHeadingEntries()
	case paletteModeDefault:
		entries = state.paletteCtrl().files()
		entries = append(entries, state.paletteHeadingEntries()...)
	}
	reg := state.cmdReg()
	if reg.enabled(cmdIDPublication) {
		entries = append(entries, decoratedPaletteEntry(reg, cmdIDPublication))
	}
	entries = append(entries, state.paletteCtrl().commands()...)
	return state.chrome.prioritizeFrequent(entries)
}
