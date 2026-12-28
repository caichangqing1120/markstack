package main

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

type paletteMode uint8

const (
	paletteModeDefault paletteMode = iota
	paletteModeFiles
	paletteModeCommands
	paletteModeHeadings
	paletteModeReference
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

func (p paletteController) headingEntries() []paletteEntry {
	state := p.state
	cur := state.session.Current()
	if cur == nil {
		return nil
	}
	source := cur.CommittedText()
	switch cur.Kind {
	case workspace.MarkdownKind:
		state.outlinePanel.index(cur.ID, source)
		state.outlines = state.outlinePanel.Entries
	case workspace.RichHTMLKind:
		state.outlines = state.html.richHTMLHeadingEntries()
	default:
		return nil
	}
	entries := make([]paletteEntry, 0, len(state.outlines))
	last, lineNo := 0, 1
	for index, entry := range state.outlines {
		idx := index
		offset := max(0, min(entry.Start, len(source)))
		if offset < last {
			last, lineNo = 0, 1
		}
		lineNo += strings.Count(source[last:offset], "\n")
		last = offset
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
		if cur.Kind == workspace.MarkdownKind {
			entries[len(entries)-1].beside = func() {
				if cur.CommittedText() == source {
					state.referenceDocument(cur, entry.Start)
				}
			}
		}
	}
	return entries
}

func (p paletteController) entriesForMode(mode paletteMode) []paletteEntry {
	var entries []paletteEntry
	switch mode {
	case paletteModeFiles:
		return p.files()
	case paletteModeHeadings:
		return p.headingEntries()
	case paletteModeDefault:
		entries = p.files()
		entries = append(entries, p.headingEntries()...)
	}
	reg := p.registry()
	if reg.enabled(cmdIDPublication) {
		entries = append(entries, decoratedPaletteEntry(reg, cmdIDPublication))
	}
	entries = append(entries, p.commands()...)
	return p.state.chrome.prioritizeFrequent(entries)
}
