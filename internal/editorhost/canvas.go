package editorhost

import (
	"sort"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/editorcore"
	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

// Canvas is computed once per acknowledged snapshot. Only the backend derives
// source coordinates for writes, even when the view has an entire document.
func (b Buffer) Canvas(readOnly bool) ([]protocol.Block, error) {
	src := []byte(b.Source)
	var blocks []Block
	loc, spans := markdownedit.LocateInlinesWithBlocks(b.Source, func(parsed []markdownedit.Block) {
		blocks = b.displayBlocks(parsed)
	})
	rows := make([]protocol.Block, len(blocks))
	for i, v := range blocks {
		preview, err := b.Preview(v)
		if err != nil {
			return nil, err
		}
		row := protocol.Block{Kind: string(v.Kind), Text: v.Text, Preview: preview, Editable: v.Editable && !readOnly, Task: v.Task, Checked: v.Checked}
		if i < len(loc.Blocks) {
			block := loc.Blocks[i]
			if inner, ok := containerBody(src, block); ok {
				row.Text = inner.Visible
				row.Editable = !readOnly
			}
			if block.Kind == markdownedit.Table {
				row.TableSlots = len(block.Cells)
				for _, c := range block.Cells {
					if c.Editable && len(c.Visible) <= MaxInput {
						row.Cells = append(row.Cells, protocol.Cell{Row: c.Row, Column: c.Column, Text: c.Visible})
					}
				}
				row.Editable = !readOnly && len(row.Cells) > 0
			}
			first := sort.Search(len(spans), func(k int) bool { return spans[k].Span.Start >= block.Start })
			if targets := imageTargets(src, block, spans[first:]); len(targets) != 0 {
				row.Text = imageText(src, block)
				row.Editable = !readOnly && !block.HasRawInlineHTML && imageEnd(src, block)-block.Start <= MaxInput && len(row.Text) <= MaxInput
				row.Image, row.ImageTargets = true, targets
			}
			if block.Visible == row.Text || row.Image && strings.HasPrefix(row.Text, block.Visible) {
				for _, in := range spans[first:] {
					if in.Span.Start >= block.End {
						break
					}
					if in.Span.End > block.End {
						continue
					}
					row.Styles = append(row.Styles, protocol.Style{Start: loc.SourceToVisible(i, in.Content.Start), End: loc.SourceToVisible(i, in.Content.End), Kind: in.Kind})
				}
			}
		}
		rows[i] = row
	}
	return rows, nil
}

func imageParagraph(src []byte, block markdownedit.Block) bool {
	if block.Kind != markdownedit.Paragraph || block.Start < 0 || block.End > len(src) || block.End <= block.Start {
		return false
	}
	raw := src[block.Start:block.End]
	if !strings.Contains(string(raw), "![") {
		return false
	}
	for _, in := range markdownedit.ParseInlines(src) {
		if in.Kind == "image" && in.Span.Start >= block.Start && in.Span.End <= block.End {
			return true
		}
	}
	return false
}

func (b Buffer) replaceRange(start, end int, text string) (Edit, error) {
	if start < 0 || end < start || end > len(b.Source) || end-start > MaxInput {
		return Edit{}, ErrInvalidRange
	}
	patches := command.Diff([]byte(b.Source[start:end]), []byte(text))
	if len(patches) == 0 {
		return Edit{Next: b.Source}, nil
	}
	d := patches[0]
	return b.diff([]byte(b.Source[:start+d.Start] + editorcore.NormalizeMarkdownNewlines(d.Text, b.Newline()) + b.Source[start+d.End:]))
}

func (b Buffer) result(r command.Result) (Edit, error) {
	if r.Err != nil {
		return Edit{}, r.Err
	}
	if len(r.SourceEdits) > 0 {
		next, err := editing.MaterializeSourceSliceEdits(b.Source, r.SourceEdits, b.Newline(), MaxSnapshot)
		if err != nil {
			return Edit{}, err
		}
		return b.diff([]byte(next))
	}
	return b.diff(command.Apply([]byte(b.Source), r.Patches))
}

func (b Buffer) inline(src []byte, block markdownedit.Block, c Change) (Edit, error) {
	if c.Start < 0 || c.End <= c.Start || c.End > len(block.Visible) || !utf8.ValidString(block.Visible[:c.Start]) || !utf8.ValidString(block.Visible[:c.End]) {
		return Edit{}, ErrInvalidRange
	}
	loc := markdownedit.NewLocator(src)
	if c.Index >= len(loc.Blocks) || loc.Blocks[c.Index].Visible != block.Visible {
		return Edit{}, ErrInvalidRange
	}
	a, z := loc.VisibleToSource(c.Index, c.Start), loc.VisibleToSourceUpstream(c.Index, c.End)
	if a < block.Start || z > block.End || a >= z {
		return Edit{}, ErrInvalidRange
	}
	sel := editing.TextSelection(a, z)
	if c.Action == "link" {
		return b.result(command.SetLink(src, sel, c.Text, b.Newline()))
	}
	kind := map[string]command.InlineKind{"**": command.Strong, "*": command.Emphasis, "~~": command.Strike, "==": command.Highlight, "`": command.Code}[c.Action]
	return b.result(command.ToggleInline(src, sel, kind, b.Newline()))
}

func (b Buffer) structure(src []byte, blocks []markdownedit.Block, c Change) (Edit, error) {
	snap := markdownedit.ParseSnapshot(src)
	unit, ok := command.GutterUnitAt(snap, blocks[c.Index].Start)
	if !ok {
		return Edit{}, ErrInvalidRange
	}
	nl := b.Newline()
	if c.Action == "up" || c.Action == "down" {
		step := -1
		if c.Action == "down" {
			step = 1
		}
		for i := c.Index + step; i >= 0 && i < len(blocks); i += step {
			target, ok := command.GutterUnitAt(snap, blocks[i].Start)
			if !ok || target.Node.Span == unit.Node.Span || target.Node.Span.Start >= unit.Node.Span.Start && target.Node.Span.Start < unit.Node.Span.End {
				continue
			}
			drop, ok := command.GutterDropTarget(snap, unit, target, step > 0)
			if !ok {
				return Edit{}, ErrInvalidRange
			}
			return b.result(command.MoveBlockUnit(src, blocks[c.Index].Start, drop, nl))
		}
		return Edit{}, ErrInvalidRange
	}
	start, end := unit.Node.Span.Start, unit.Node.Span.End
	if start < 0 || end <= start || end > len(src) {
		return Edit{}, ErrInvalidRange
	}
	if c.Action == "range" {
		from, to, ok := rangeBounds(snap, blocks, c.Index, c.End)
		if !ok || strings.TrimSpace(c.Text) == "" {
			return Edit{}, ErrInvalidRange
		}
		return b.replaceRange(from, to, c.Text)
	}
	if c.Action == "delete" {
		// Never implicitly delete children with their parent.
		if c.Index+1 < len(blocks) && blocks[c.Index+1].Start < end {
			return Edit{}, ErrInvalidRange
		}
		for end < len(src) && (src[end] == '\n' || src[end] == '\r') {
			end++
		}
		if end == len(src) {
			for start > 0 && (src[start-1] == '\n' || src[start-1] == '\r') {
				start--
			}
			tail := ""
			if start > 0 && strings.HasSuffix(b.Source, "\n") {
				tail = "\n"
				if strings.HasSuffix(b.Source, "\r\n") {
					tail = "\r\n"
				}
			}
			return b.diff([]byte(b.Source[:start] + tail))
		}
		return b.diff([]byte(b.Source[:start] + b.Source[end:]))
	}
	if strings.TrimSpace(c.Text) == "" {
		return Edit{}, ErrInvalidRange
	}
	text := editorcore.NormalizeMarkdownNewlines(c.Text, nl)
	if c.Action == "before" {
		return b.diff([]byte(b.Source[:start] + text + nl + nl + b.Source[start:]))
	}
	for end > start && (src[end-1] == '\r' || src[end-1] == '\n') {
		end--
	}
	return b.diff([]byte(b.Source[:end] + nl + nl + text + b.Source[end:]))
}

// ParagraphRange returns the same parser-owned boundaries used by range edits.
func (b Buffer) ParagraphRange(first, last int) (string, bool) {
	src := []byte(b.Source)
	snap := markdownedit.ParseSnapshot(src)
	blocks := markdownedit.Parse(src)
	from, to, ok := rangeBounds(snap, blocks, first, last)
	if !ok {
		return "", false
	}
	return b.Source[from:to], true
}

func rangeBounds(snap *markdownedit.Snapshot, blocks []markdownedit.Block, first, last int) (int, int, bool) {
	if first < 0 || last <= first || last >= len(blocks) {
		return 0, 0, false
	}
	for _, block := range blocks[first : last+1] {
		if _, ok := containerBody(snap.Source, block); !ok && !displayBlock(block).Editable && !imageParagraph(snap.Source, block) {
			return 0, 0, false
		}
	}
	a, ok := command.GutterUnitAt(snap, blocks[first].Start)
	z, valid := command.GutterUnitAt(snap, blocks[last].Start)
	start, end := a.Node.Span.Start, z.Node.Span.End
	if !ok || !valid || end <= start || start < 0 || end > len(snap.Source) || first > 0 && blocks[first-1].Start >= start || last+1 < len(blocks) && blocks[last+1].Start < end {
		return 0, 0, false
	}
	end = contentEnd(string(snap.Source), end)
	return start, end, end > start && end-start <= MaxInput
}

// The separator after the selected range belongs to the following block.
func contentEnd(src string, end int) int {
	for end > 0 && (src[end-1] == '\n' || src[end-1] == '\r') {
		end--
	}
	return end
}

// The general parser conservatively locks fully styled lists and quotes.
// For a single self-contained body, edit its inline projection and keep the
// container prefix outside the replacement. Never loosen desktop editability.
func containerBody(src []byte, block markdownedit.Block) (markdownedit.Block, bool) {
	if block.Editable {
		return markdownedit.Block{}, false
	}
	return inlineContainerBody(src, block)
}

func inlineContainerBody(src []byte, block markdownedit.Block) (markdownedit.Block, bool) {
	if block.Task || block.Kind != markdownedit.ListItem && block.Kind != markdownedit.Quote || block.Start < 0 || block.End > len(src) || block.Start >= block.End || block.End-block.Start > MaxInput {
		return markdownedit.Block{}, false
	}
	raw := src[block.Start:block.End]
	if strings.ContainsAny(string(raw), "\r\n") {
		return markdownedit.Block{}, false
	}
	bodies := markdownedit.Parse(raw)
	if len(bodies) != 1 || bodies[0].Kind != markdownedit.Paragraph || !bodies[0].Editable || bodies[0].Visible == string(raw) ||
		block.Editable && block.Visible != bodies[0].Visible {
		return markdownedit.Block{}, false
	}
	return bodies[0], true
}

// A caret at the end of the rendered line sits after any closing markers.
// Replacing visible text normally inherits the style of the preceding run.
func replaceVisible(src []byte, block markdownedit.Block, c Change) ([]byte, error) {
	text := c.Text
	if block.Styled() && c.Start == c.End && c.End == len(text) &&
		len(text) > len(block.Visible) && strings.HasPrefix(text, block.Visible) &&
		block.CaretSourceOffset(len(block.Visible)) < block.End && !strings.ContainsAny(text, "\r\n") {
		suffix := text[len(block.Visible):]
		next := make([]byte, 0, len(src)+len(suffix))
		next = append(next, src[:block.End]...)
		next = append(next, suffix...)
		next = append(next, src[block.End:]...)
		// Appending a letter directly after __ can turn the delimiters
		// into literal text. Keep native replacement semantics in that case.
		for _, v := range markdownedit.Parse(next) {
			if v.Start == block.Start && v.End == block.End+len(suffix) && v.Kind == block.Kind &&
				v.Editable && v.Styled() && v.Visible == text && v.Task == block.Task && v.Checked == block.Checked {
				return next, nil
			}
		}
	}
	return markdownedit.Replace(src, block, text)
}

func (b Buffer) replaceContainer(src []byte, blocks []markdownedit.Block, c Change, inner markdownedit.Block) (Edit, error) {
	block := blocks[c.Index]
	raw, err := replaceVisible(src[block.Start:block.End], inner, c)
	if err != nil {
		return Edit{}, err
	}
	next := []byte(b.Source[:block.Start] + string(raw) + b.Source[block.End:])
	after := markdownedit.Parse(next)
	if len(after) != len(blocks) || after[c.Index].Kind != block.Kind {
		return Edit{}, ErrInvalidRange
	}
	visible := after[c.Index].Visible
	if projected, ok := containerBody(next, after[c.Index]); ok {
		visible = projected.Visible
	}
	if visible != c.Text {
		return Edit{}, ErrInvalidRange
	}
	return b.diff(next)
}
