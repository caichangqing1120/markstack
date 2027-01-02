package editorhost

import (
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/editorcore"
	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
)

// Buffer is a disposable projection of the host's live buffer. It never
// consults the filesystem (the host may have unsaved edits).
type Buffer struct {
	Source     string `json:"source"`
	LineEnding string `json:"lineEnding"`
}

const (
	MaxSnapshot = 256 << 10 // Lithe Viva's limit for one Markdown control
	MaxInput    = 64 << 10  // VivaInputState
)

var ErrTooLarge = errors.New("document exceeds the native view limit")

// Block uses the Markdown parser's stable order within one captured version.
// Offsets are byte positions into the original source, not the rendered text.
type Block struct {
	Kind                    markdownedit.Kind
	Text                    string
	Start, End              int
	Editable, Task, Checked bool
}

type Change = protocol.Change

// Positions in the public editor API are one-based UTF-16, including for
// supplementary-plane characters. A CRLF is a single indivisible line break.
type Position struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type Edit struct {
	Focus      *protocol.Focus
	Start, End Position
	Text       string
	Next       string
	From, To   int
}

func position(src string, at int) (Position, error) {
	if at < 0 || at > len(src) || (at < len(src) && (!utf8.RuneStart(src[at]) || (at > 0 && src[at-1] == '\r' && src[at] == '\n'))) {
		return Position{}, ErrInvalidRange
	}
	p := Position{Line: 1, Column: 1}
	// Lithe's rope splits lines on LF only. A bare CR occupies a UTF-16
	// column. A CRLF can never be split by the range check above.
	for _, r := range src[:at] {
		if r == '\n' {
			p.Line++
			p.Column = 1
		} else {
			p.Column += utf16.RuneLen(r)
		}
	}
	return p, nil
}

func displayBlock(b markdownedit.Block) Block {
	text, editable := b.Visible, b.Editable
	switch b.Kind {
	case markdownedit.Paragraph, markdownedit.Heading, markdownedit.ListItem, markdownedit.Quote:
	case markdownedit.FencedCode:
		text, editable = b.Code.Visible, b.Code.Editable
	default:
		editable = false
	}
	return Block{Kind: b.Kind, Text: text, Start: b.Start, End: b.End, Task: b.Task, Checked: b.Checked, Editable: editable && len(text) <= MaxInput}
}

func (b Buffer) Blocks() []Block {
	return b.displayBlocks(markdownedit.Parse([]byte(b.Source)))
}

func (b Buffer) displayBlocks(parsed []markdownedit.Block) []Block {
	if strings.Trim(strings.TrimPrefix(b.Source, "\ufeff"), " \t\r\n") == "" {
		return []Block{{Kind: markdownedit.Paragraph, Editable: true}}
	}
	result := make([]Block, len(parsed))
	for i, block := range parsed {
		result[i] = displayBlock(block)
		// Goldmark's fenced block range covers its body lines only. Include
		// both validated delimiters in the preview, including an empty fence.
		if block.Kind == markdownedit.FencedCode && block.Code.Editable && !block.Code.Math {
			start := block.Code.Start
			if start > 0 && start <= len(b.Source) && block.Code.End >= start && block.Code.End <= len(b.Source) {
				result[i].Start = strings.LastIndexByte(b.Source[:start-1], '\n') + 1
				result[i].End = block.Code.End
			}
		}
	}
	return result
}

// Newline matches the host's first line separator, including mixed documents.
func (b Buffer) Newline() string {
	i := strings.IndexByte(b.Source, '\n')
	if i > 0 && b.Source[i-1] == '\r' || i < 0 && b.LineEnding == "crlf" {
		return "\r\n"
	}
	return "\n"
}

// Change accepts visible text, never a client-supplied source patch. Reparse
// the exact snapshot and let MarkStack validate the projection before diffing.
func (b Buffer) Change(c Change) (Edit, error) {
	if c.Trailing < 0 || c.Trailing > MaxInput || c.Trailing != 0 && c.Action != "" {
		return Edit{}, ErrInvalidRange
	}
	if len(b.Source) > MaxSnapshot {
		return Edit{}, ErrTooLarge
	}
	if !utf8Text(b.Source) || !utf8Text(c.Text) || len(c.Text) > MaxInput || c.Index < 0 {
		return Edit{}, ErrInvalidRange
	}
	src := []byte(b.Source)
	if c.Action == "selection" {
		return b.replaceSelection(c)
	}
	if c.Action == "append" {
		if strings.TrimSpace(c.Text) == "" {
			return Edit{}, ErrInvalidRange
		}
		// Leave existing blank lines and the final line-ending convention intact.
		nl, join, end := b.Newline(), "", ""
		if len(src) > 0 {
			join = nl + nl
			if strings.HasSuffix(b.Source, "\n") {
				join, end = nl, nl
				if strings.HasSuffix(b.Source, nl+nl) {
					join = ""
				}
			}
		}
		more := editorcore.NormalizeMarkdownNewlines(c.Text, nl)
		return b.diff([]byte(b.Source + join + more + end))
	}
	if strings.Trim(strings.TrimPrefix(b.Source, "\ufeff"), " \t\r\n") == "" && c.Index == 0 && c.Action == "" {
		at := len(b.Source) - len(strings.TrimPrefix(b.Source, "\ufeff"))
		typed := strings.Repeat(b.Newline(), c.Trailing)
		if !strings.HasPrefix(b.Source[at:], typed) {
			return Edit{}, ErrInvalidRange
		}
		return b.writeText(c, at, at+len(typed), editorcore.NormalizeMarkdownNewlines(c.Text, b.Newline()))
	}
	blocks := markdownedit.Parse(src)
	if c.Index >= len(blocks) {
		return Edit{}, ErrInvalidRange
	}
	block := blocks[c.Index]
	if c.Action == "cell" {
		if block.Kind != markdownedit.Table || c.Row < 0 || c.Column < 0 {
			return Edit{}, ErrInvalidRange
		}
		return b.result(command.ReplaceTableCell(src, block, c.Row, c.Column, c.Text, b.Newline()))
	}
	if inner, ok := containerBody(src, block); ok {
		block.Editable, block.Visible = true, inner.Visible
		if c.Action == "" {
			if strings.HasPrefix(c.Text, inner.Visible+"\n") {
				return b.rewrite(block, c)
			}
			return b.replaceContainer(src, blocks, c, inner)
		}
	}
	view := displayBlock(block)
	if imageParagraph(src, block) {
		if c.Action == "" {
			return b.imageEdit(block, c)
		}
		if block.End-block.Start <= MaxInput {
			switch c.Action {
			case "before", "after", "range", "up", "down", "delete":
				return b.structure(src, blocks, c)
			}
		}
	}
	if !view.Editable {
		return Edit{}, markdownedit.ErrReadOnlyBlock
	}
	var next []byte
	var err error
	switch c.Action {
	case "":
		if c.Trailing != 0 {
			return b.rewrite(block, c)
		}
		if view.Text == c.Text {
			return b.diff(src)
		}
		if block.Kind == markdownedit.FencedCode {
			next, err = markdownedit.ReplaceCode(src, block, c.Text)
		} else {
			next, err = replaceVisible(src, block, c)
			// Undoing a suffix insertion may leave an entirely styled item.
			// The general parser then locks it, even though its body is editable.
			if errors.Is(err, markdownedit.ErrReadOnlyBlock) && block.Styled() && c.Text != "" && strings.HasPrefix(block.Visible, c.Text) {
				if inner, ok := inlineContainerBody(src, block); ok {
					return b.replaceContainer(src, blocks, c, inner)
				}
			}
			if errors.Is(err, markdownedit.ErrReadOnlyBlock) || block.Start == block.End && block.Editable {
				return b.rewrite(block, c)
			}
		}
	case "up", "down", "delete", "before", "after", "range":
		return b.structure(src, blocks, c)
	case "body", "quote", "bullet", "todo", "h1", "h2", "h3":
		if (block.Kind != markdownedit.Paragraph && block.Kind != markdownedit.Heading && block.Kind != markdownedit.Quote && block.Kind != markdownedit.ListItem) || strings.ContainsAny(view.Text, "\r\n") {
			return Edit{}, markdownedit.ErrReadOnlyBlock
		}
		kind, level := markdownedit.Paragraph, 0
		switch c.Action {
		case "h1", "h2", "h3":
			kind, level = markdownedit.Heading, int(c.Action[1]-'0')
		case "quote":
			kind = markdownedit.Quote
		case "bullet":
			kind = markdownedit.ListItem
		case "todo":
			kind, level = markdownedit.ListItem, 2
		}
		result := command.SetBlockKind(src, editing.TextSelection(block.Start, block.Start), kind, level, b.Newline())
		if result.Err != nil {
			return Edit{}, result.Err
		}
		next = command.Apply(src, result.Patches)
		updated := markdownedit.Parse(next)
		if kind == markdownedit.Paragraph && (block.Kind == markdownedit.ListItem || block.Kind == markdownedit.Quote) && len(updated) < len(blocks) {
			// Otherwise CommonMark can fold this line into the preceding item.
			line := strings.LastIndexByte(b.Source[:block.Start], '\n') + 1
			if line > 0 {
				next = []byte(string(next[:line]) + b.Newline() + string(next[line:]))
				updated = markdownedit.Parse(next)
			}
		}
		if len(updated) != len(blocks) || updated[c.Index].Kind != kind || updated[c.Index].Visible != block.Visible {
			return Edit{}, markdownedit.ErrReadOnlyBlock
		}
	case "task":
		next, err = markdownedit.ToggleTask(src, block)
	case "link", "**", "*", "~~", "==", "`":
		return b.inline(src, block, c)
	default:
		return Edit{}, ErrInvalidRange
	}
	if err != nil {
		return Edit{}, err
	}
	return b.diff(next)
}

func (b Buffer) diff(next []byte) (Edit, error) {
	if len(next) > MaxSnapshot {
		return Edit{}, ErrTooLarge
	}
	if !utf8.Valid(next) {
		return Edit{}, ErrInvalidRange
	}
	e := Edit{Next: string(next)}
	patches := command.Diff([]byte(b.Source), next)
	if len(patches) == 0 {
		return e, nil
	}
	delta := patches[0]
	var err error
	if e.Start, err = position(b.Source, delta.Start); err != nil {
		return Edit{}, err
	}
	if e.End, err = position(b.Source, delta.End); err != nil {
		return Edit{}, err
	}
	e.From, e.To, e.Text = delta.Start, delta.End, delta.Text
	return e, nil
}

// presentation handles self-contained, recognized HTML only. Unknown markup,
// incomplete tags and text contained in a fenced block remain literal. Nothing
// in this display path becomes an input to the editor's source patch.
func presentation(k markdownedit.Kind, raw string) string {
	if (k == markdownedit.Raw || k == markdownedit.AlignedHTMLCard) && strings.HasPrefix(strings.TrimSpace(raw), "<") {
		if _, body, ok := markdownsyntax.ParseAlignedHTMLBlock(raw); ok {
			return body
		}
	}
	return raw
}

func (b Buffer) Preview(block Block) (string, error) {
	src := b.Source
	if block.Start < 0 || block.Start > block.End || block.End > len(src) {
		return "", ErrInvalidRange
	}
	a := strings.LastIndexByte(src[:block.Start], '\n') + 1
	z := block.End
	if z > 0 && src[z-1] == '\n' && block.Kind != markdownedit.FencedCode {
		z--
	} else if i := strings.IndexByte(src[z:], '\n'); i != -1 {
		z += i
	} else {
		z = len(src)
	}
	if z < a {
		return "", ErrInvalidRange
	}
	return presentation(block.Kind, strings.TrimSuffix(src[a:z], "\r")), nil
}

func (b Buffer) Reading() string {
	if !strings.Contains(b.Source, "<") {
		return b.Source
	}
	var out strings.Builder
	at := 0
	for _, block := range b.Blocks() {
		if block.Start < at || block.Start >= block.End || block.End > len(b.Source) {
			continue
		}
		raw := strings.TrimRight(b.Source[block.Start:block.End], "\r\n")
		if display := presentation(block.Kind, raw); display != raw {
			out.WriteString(b.Source[at:block.Start])
			out.WriteString(display)
			at = block.Start + len(raw)
		}
	}
	if at == 0 {
		return b.Source
	}
	out.WriteString(b.Source[at:])
	return out.String()
}
