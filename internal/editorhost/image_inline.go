package editorhost

import (
	"slices"
	"strings"

	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

// Keep every destination (including its title and original whitespace) outside
// the field. The full parser also resolves reference-style image definitions.
func imageTargets(src []byte, b markdownedit.Block, spans []markdownedit.InlineSpan) []string {
	if b.Kind != markdownedit.Paragraph {
		return nil
	}
	var out []string
	for _, in := range spans {
		if in.Span.Start >= b.End {
			break
		}
		if in.Kind == "image" && in.Span.Start >= b.Start && in.Span.End <= b.End {
			target := string(src[in.Content.End+1 : in.Span.End])
			if target == "" || target == "[]" {
				// A shortcut or collapsed reference resolves by its own label.
				// Keep that label immutable even if another valid reference exists.
				target = string(src[in.Span.Start:in.Span.End])
			}
			out = append(out, target)
		}
	}
	return out
}

func imageEnd(src []byte, b markdownedit.Block) int {
	end := b.End
	for end < len(src) && src[end] == ' ' {
		end++
	}
	if end == len(src) || src[end] == '\n' || src[end] == '\r' {
		return end
	}
	return b.End
}

func imageText(src []byte, b markdownedit.Block) string {
	// An image with no label has no visible text leaf. The locator then
	// exposes raw bytes for navigation. Never seed an editor with that fallback.
	value := b.Visible
	if value == string(src[b.Start:b.End]) {
		value = ""
	}
	return value + string(src[b.End:imageEnd(src, b)])
}

func (b Buffer) imageEdit(block markdownedit.Block, c Change) (Edit, error) {
	if block.End-block.Start > MaxInput {
		return Edit{}, ErrTooLarge
	}
	src := []byte(b.Source)
	loc, spans := markdownedit.LocateInlines(b.Source)
	if c.Index >= len(loc.Blocks) || block.HasRawInlineHTML {
		return Edit{}, ErrInvalidRange
	}
	current := loc.Blocks[c.Index]
	targets := imageTargets(src, current, spans)
	if current.Start != block.Start || current.End != block.End || len(targets) == 0 {
		return Edit{}, ErrInvalidRange
	}
	visible := imageText(src, current)
	lineEnd := imageEnd(src, current)
	if lineEnd-current.Start > MaxInput {
		return Edit{}, ErrTooLarge
	}
	old := visible + strings.Repeat("\n", c.Trailing)
	deltas := command.Diff([]byte(old), []byte(c.Text))
	if len(deltas) == 0 {
		return Edit{Next: b.Source}, nil
	}
	d := deltas[0]
	// Return and the preceding characters can arrive together. Project the
	// text first, then insert the line break outside the closing delimiter.
	if c.Trailing == 0 && d.End == len(visible) {
		if line, _, ok := strings.Cut(d.Text, "\n"); ok && (line != "" || d.Start != d.End) {
			first := Change{Index: c.Index, Text: visible[:d.Start] + line}
			base, err := b.imageEdit(block, first)
			if err != nil {
				return Edit{}, err
			}
			next, err := (Buffer{Source: base.Next, LineEnding: b.LineEnding}).Change(c)
			if err != nil {
				return Edit{}, err
			}
			e, err := b.diff([]byte(next.Next))
			e.Focus = next.Focus
			return e, err
		}
	}
	from, to := loc.VisibleToSource(c.Index, d.Start), loc.VisibleToSourceUpstream(c.Index, d.End)
	// The parser excludes trailing spaces. Expose these exact bytes as
	// ordinary writable text after the final inline.
	bodyLen := len(visible) - (lineEnd - current.End)
	if lineEnd > current.End && d.Start >= bodyLen {
		from = current.End + d.Start - bodyLen
	}
	if d.End > bodyLen {
		to = current.End + d.End - bodyLen
	}
	if d.Start == d.End {
		to = from
	}
	// A standalone picture is an editable caption, even when initially empty.
	if len(targets) == 1 && current.End == lineEnd {
		for _, in := range spans {
			if in.Kind == "image" && in.Span.Start == current.Start && in.Span.End == current.End && in.Content.Start == in.Content.End {
				from, to = in.Content.Start, in.Content.End
				break
			}
		}
	}
	if c.Trailing > 0 || d.Start == d.End && d.Start == len(visible) && strings.HasPrefix(d.Text, "\n") {
		// Continue writing below the image. Only consume separators inserted
		// by a previous Return in the acknowledged revision.
		suffix := strings.Repeat(b.Newline(), c.Trailing)
		end := lineEnd + len(suffix)
		if d.Start < len(visible) || !strings.HasPrefix(b.Source[lineEnd:], suffix) ||
			c.Trailing > 0 && end < len(b.Source) && b.Source[end] != '\r' && b.Source[end] != '\n' {
			return Edit{}, ErrInvalidRange
		}
		from = lineEnd + (d.Start-len(visible))*len(b.Newline())
		to = lineEnd + (d.End-len(visible))*len(b.Newline())
		e, err := b.writeText(c, from, to, editorcore.NormalizeMarkdownNewlines(d.Text, b.Newline()))
		if err != nil || e.Focus == nil || e.Focus.Index != c.Index {
			return e, err
		}
		updated, inlines := markdownedit.LocateInlines(e.Next)
		if c.Index >= len(updated.Blocks) {
			return Edit{}, ErrInvalidRange
		}
		row := updated.Blocks[c.Index]
		if !slices.Equal(targets, imageTargets([]byte(e.Next), row, inlines)) {
			return Edit{}, markdownedit.ErrReadOnlyBlock
		}
		e.Focus.Caret = len(imageText([]byte(e.Next), row)) + e.Focus.Trailing
		return e, nil
	}
	// A drag across an image, link or other hidden delimiter must never erase
	// its original markup. Visible offsets are valid only within one text run.
	if from < block.Start || to > lineEnd || from > to ||
		editorcore.NormalizeMarkdownNewlines(b.Source[from:to], "\n") != old[d.Start:d.End] {
		return Edit{}, markdownedit.ErrReadOnlyBlock
	}
	next := b.Source[:from] + editorcore.NormalizeMarkdownNewlines(d.Text, b.Newline()) + b.Source[to:]
	check, after := markdownedit.LocateInlines(next)
	if len(check.Blocks) != len(loc.Blocks) {
		return Edit{}, markdownedit.ErrReadOnlyBlock
	}
	updated := check.Blocks[c.Index]
	if updated.Start != current.Start || imageEnd([]byte(next), updated) != lineEnd+len(next)-len(b.Source) || updated.HasRawInlineHTML ||
		!slices.Equal(targets, imageTargets([]byte(next), updated, after)) || imageText([]byte(next), updated) != c.Text {
		return Edit{}, markdownedit.ErrReadOnlyBlock
	}
	return b.diff([]byte(next))
}
