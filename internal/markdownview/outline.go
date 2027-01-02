package markdownview

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
)

// Outline keeps the source index separate from pointer, scroll and drag
// state. Retain only a privately parsed document for source-mode queries.
type Outline struct {
	Source        string
	Entries       []Entry
	Anchors       map[string]int
	Folded        map[string]bool
	Rows          []int
	Query         string
	Revision      uint64
	IndexDirty    bool
	parsed        markdown.Document
	parsedCurrent bool
}

func (o *Outline) Rebuild(source string, parsed *markdown.Document) {
	o.Source = source
	o.parsedCurrent = parsed == nil
	if parsed == nil {
		Parse(&o.parsed, source, false)
		parsed = &o.parsed
	} else {
		// Do not keep the previous document alive after switching tabs.
		o.parsed = markdown.Document{}
	}
	o.Entries = outlineFrom(source, parsed)
	o.Anchors = make(map[string]int, len(o.Entries))
	for i, entry := range o.Entries {
		o.Anchors[entry.Anchor] = i
	}
	o.Revision++
	o.IndexDirty = true
}

// FocusRange returns the source paragraph for focus mode. A borrowed preview
// can be mutated on the next frame, so rebuild lazily after a view change.
func (o *Outline) FocusRange(at int) (int, int) {
	if !o.parsedCurrent {
		Parse(&o.parsed, o.Source, false)
		o.parsedCurrent = true
	}
	blocks := o.parsed.Blocks
	i := sort.Search(len(blocks), func(i int) bool { return blocks[i].End >= at })
	if i < len(blocks) && blocks[i].Start <= at {
		return blocks[i].Start, blocks[i].End
	}
	return at, at
}

type Entry struct {
	Title      string
	Level      int
	Rune       int
	Start, End int
	Anchor     string
}

func OutlineOf(source string) []Entry {
	var parsed markdown.Document
	Parse(&parsed, source, false)
	return outlineFrom(source, &parsed)
}

func setextOutlineHeading(source string, parsed *markdown.Document, block *markdown.Block) (string, int, bool) {
	if block.Kind != markdown.Paragraph || block.Info != AlignedCardInfo+"left" || block.Start < 0 || block.End <= block.Start || block.End > len(source) {
		return "", 0, false
	}
	raw := source[block.Start:block.End]
	trimmedRaw := strings.TrimLeft(raw, " \t")
	if trimmedRaw == "" || trimmedRaw[0] == '<' || !strings.ContainsRune(raw, '\n') {
		return "", 0, false
	}
	line := strings.TrimSpace(block.Text)
	if line == "" {
		var proj strings.Builder
		for _, span := range parsed.Spans(block) {
			proj.WriteString(span.Text)
		}
		line = strings.TrimSpace(proj.String())
	}
	level := 0
	title := ""
	switch {
	case strings.HasPrefix(line, "## "):
		level = 2
		title = strings.TrimSpace(line[3:])
	case strings.HasPrefix(line, "# "):
		level = 1
		title = strings.TrimSpace(line[2:])
	default:
		return "", 0, false
	}
	withoutTail := strings.TrimRight(raw, "\r\n")
	lastNL := strings.LastIndexByte(withoutTail, '\n')
	if lastNL < 0 {
		return "", 0, false
	}
	underline := strings.TrimSpace(withoutTail[lastNL+1:])
	want := "="
	if level == 2 {
		want = "-"
	}
	if underline == "" || strings.Trim(underline, want) != "" {
		return "", 0, false
	}
	// The card contains an equivalent ATX heading. Parse its inline syntax
	// before flattening line breaks, so escaped and code literals stay intact.
	if strings.Contains(line, "<br") {
		var nested markdown.Document
		ParseProjection(&nested, line, false, false)
		if len(nested.Blocks) == 1 && nested.Blocks[0].Kind == markdown.Heading {
			title = Plain(&nested, 0)
		}
	}
	return title, level, true
}

func outlineFrom(source string, parsed *markdown.Document) []Entry {
	var entries []Entry
	used := make(map[string]int)
	byteOffset, runeOffset := 0, 0
	for index := range parsed.Blocks {
		block := &parsed.Blocks[index]
		title := ""
		level := 0
		if block.Start < byteOffset || block.Start > len(source) || block.End < block.Start || block.End > len(source) {
			continue
		}
		if block.Kind == markdown.Heading {
			var titleBuilder strings.Builder
			for _, span := range parsed.Spans(block) {
				titleBuilder.WriteString(span.Text)
			}
			title, level = titleBuilder.String(), block.Level
		} else if stTitle, stLevel, ok := setextOutlineHeading(source, parsed, block); ok {
			title, level = stTitle, stLevel
		} else {
			continue
		}
		if strings.ContainsRune(title, '\n') {
			title = strings.Join(strings.Fields(title), " ")
		}
		runeOffset += utf8.RuneCountInString(source[byteOffset:block.Start])
		byteOffset = block.Start
		anchor := markdownsyntax.HeadingAnchor(title, used)
		entries = append(entries, Entry{Title: title, Level: level, Rune: runeOffset, Start: block.Start, End: block.End, Anchor: anchor})
	}
	return entries
}

// VisibleRows reuses the filtered rows until the query or heading index
// changes. The caller supplies the same spelling matcher throughout its lifetime.
func (panel *Outline) VisibleRows(query string, phonetic func(title, query string) bool) []int {
	query = strings.ToLower(strings.TrimSpace(query))
	if panel.Query == query && !panel.IndexDirty {
		return panel.Rows
	}
	panel.Query, panel.IndexDirty = query, false
	panel.Rows = panel.Rows[:0]
	hiddenBelow := 7
	for index, entry := range panel.Entries {
		if query != "" {
			if strings.Contains(strings.ToLower(entry.Title), query) || phonetic != nil && phonetic(entry.Title, query) {
				panel.Rows = append(panel.Rows, index)
			}
			continue
		}
		if entry.Level > hiddenBelow {
			continue
		}
		hiddenBelow = 7
		panel.Rows = append(panel.Rows, index)
		if panel.Folded[entry.Anchor] {
			hiddenBelow = entry.Level
		}
	}
	return panel.Rows
}

func (panel *Outline) Headings() []markdownedit.OutlineHeading {
	headings := make([]markdownedit.OutlineHeading, len(panel.Entries))
	for i, e := range panel.Entries {
		headings[i] = markdownedit.OutlineHeading{Start: e.Start, End: e.End, Level: e.Level}
	}
	return headings
}
