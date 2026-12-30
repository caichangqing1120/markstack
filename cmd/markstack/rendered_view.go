package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

type renderedEmptyTarget struct {
	afterListDeletion        bool
	index, start, end, depth int
	insert                   string
}

func renderedInputState(input *text.Editor) vivaapp.TextState {
	if input == nil {
		return vivaapp.TextState{}
	}
	return vivaapp.TextStateOf(input)
}
func restoreRenderedInputSelection(input *text.Editor, selection text.Range, reversed bool) {
	if reversed {
		selection.Start, selection.End = selection.End, selection.Start
	}
	input.SetSelection(selection)
}
func (rich *renderedEditor) emptyTargetSnapshot(current *session.Document) *renderedEmptyTarget {
	if current == nil || rich.documentID != current.ID || rich.source != current.Text() {
		return nil
	}
	if !rich.active {
		return rich.virtualBlock.emptyTarget
	}
	if !rich.virtual || rich.index < 0 || rich.block.Kind != markdownedit.Paragraph || rich.input == nil || rich.input.String() != "" ||
		rich.virtualBlock.start < 0 || rich.virtualBlock.end < rich.virtualBlock.start || rich.virtualBlock.end > len(rich.source) ||
		strings.Trim(rich.source[rich.virtualBlock.start:rich.virtualBlock.end], "\r\n") != "" {
		return nil
	}
	if _, composing := rich.input.Composition(); composing {
		return nil
	}
	return &renderedEmptyTarget{
		index: rich.index, start: rich.virtualBlock.start, end: rich.virtualBlock.end, depth: rich.virtualBlock.depth,
		insert: strings.Clone(rich.virtualBlock.insert), afterListDeletion: rich.virtualBlock.afterListDeletion,
	}
}
func (state *model) restoreRenderedEmptyTarget(current *session.Document) {
	if state.rich.active || state.table.active || state.codeBlock.active || state.selection.active {
		return
	}
	target := state.rich.emptyTargetSnapshot(current)
	if target == nil || target.index < 0 || target.depth < 0 || target.start < 0 || target.end > len(current.Text()) || target.start > target.end {
		return
	}
	source := current.Text()
	lineStart := strings.LastIndexAny(source[:target.start], "\r\n") + 1
	lineEnd := len(source)
	if offset := strings.IndexAny(source[target.end:], "\r\n"); offset >= 0 {
		lineEnd = target.end + offset
	}
	if strings.Trim(source[target.start:target.end], "\r\n") != "" ||
		strings.Trim(source[lineStart:target.start], " \t") != "" ||
		strings.Trim(source[target.end:lineEnd], " \t") != "" ||
		target.start > 0 && target.start < len(source) && source[target.start-1] == '\r' && source[target.start] == '\n' ||
		target.end > 0 && target.end < len(source) && source[target.end-1] == '\r' && source[target.end] == '\n' {
		return
	}
	for _, block := range markdownedit.Parse([]byte(source)) {
		if block.Start <= target.start && target.start < block.End || block.Start < target.end && block.End > target.start {
			return
		}
	}
	var parsed markdown.Document
	parsed.Parse(source)
	index := 0
	for _, block := range parsed.Blocks {
		if block.Start < target.start {
			index++
		}
	}
	if index != target.index {
		return
	}
	virtual := &markdownview.VirtualBlock{
		Kind: markdownedit.Paragraph, Start: target.start, End: target.end,
		Suffix: source[target.start:target.end], Insert: target.insert, Depth: target.depth, AfterListDeletion: target.afterListDeletion,
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.parsed = parsed
	state.restoreRenderedStructureView(target.index, 0, virtual)
}
func (rich *renderedEditor) virtualState() *markdownview.VirtualBlock {
	if !rich.virtual {
		return nil
	}
	return &markdownview.VirtualBlock{
		Kind: rich.block.Kind, Start: rich.virtualBlock.start, End: rich.virtualBlock.end,
		Suffix: strings.Clone(rich.virtualBlock.suffix), Insert: strings.Clone(rich.virtualBlock.insert), Depth: rich.virtualBlock.depth, Literal: rich.virtualBlock.literal, AfterListDeletion: rich.virtualBlock.afterListDeletion,
	}
}
func (state *model) restoreRenderedStructureView(index, caret int, virtual *markdownview.VirtualBlock) bool {
	if virtual == nil {
		var result gfx.EventResult
		if index < 0 || index >= len(state.parsed.Blocks) {
			return false
		}
		if state.parsed.Blocks[index].Kind == markdown.Table {
			cellBase := 0
			for previous := range index {
				if state.parsed.Blocks[previous].Kind == markdown.Table {
					cellBase += len(state.parsed.Cells(&state.parsed.Blocks[previous]))
				}
			}
			result = activateTableCell(state, cellBase)
		} else {
			result = state.activateRendered(index)
		}
		_, input := state.renderedStructureInput()
		if input == nil || caret < 0 || caret > input.RuneCount() {
			return false
		}
		input.MoveTo(caret, false)
		state.focusRequest = result.Focus
		return true
	}
	if !(activeSurfaceController{state: state}).ActivateExclusive(surfaceRich) {
		return false
	}
	rich, valid := buildRenderedVirtualEditor(state.session.Current(), index, caret, virtual)
	if !valid || index > len(state.parsed.Blocks) {
		return false
	}
	state.rich = rich
	state.focusRequest = richInputID
	return true
}
func (state *model) renderedStructureInput() (int, *text.Editor) {
	if state.codeBlock.active {
		return state.codeBlock.renderedIndex, state.codeBlock.input
	}
	if state.table.active {
		return state.table.renderedIndex, state.table.input
	}
	return state.rich.index, state.rich.input
}
func buildRenderedVirtualEditor(current *session.Document, index, caret int, virtual *markdownview.VirtualBlock) (renderedEditor, bool) {
	return newRenderedVirtualEditor(current.ID, current.Text(), index, caret, virtual)
}
func newRenderedVirtualEditor(documentID int, source string, index, caret int, virtual *markdownview.VirtualBlock) (renderedEditor, bool) {
	if index < 0 || virtual.Start < 0 || virtual.End > len(source) ||
		virtual.End-virtual.Start < len(virtual.Suffix) || virtual.Depth < 0 ||
		virtual.Kind != markdownedit.Paragraph && virtual.Kind != markdownedit.ListItem && virtual.Kind != markdownedit.Heading && virtual.Kind != markdownedit.Quote ||
		!strings.HasSuffix(source[virtual.Start:virtual.End], virtual.Suffix) {
		return renderedEditor{}, false
	}
	value := source[virtual.Start : virtual.End-len(virtual.Suffix)]
	if virtual.Literal {
		value = markdownedit.VisibleLiteralMarkdown(value)
	}
	if !utf8.ValidString(source[:virtual.Start]) || !utf8.ValidString(value) || caret < 0 || caret > utf8.RuneCountInString(value) {
		return renderedEditor{}, false
	}
	rich := renderedEditor{
		active: true, virtual: true, index: index, documentID: documentID, source: source,
		input: text.NewEditor(value), block: markdownedit.Block{Kind: virtual.Kind},
		virtualBlock: renderedVirtualBlock{
			start: virtual.Start, end: virtual.End, suffix: virtual.Suffix,
			insert: virtual.Insert, depth: virtual.Depth, literal: virtual.Literal, afterListDeletion: virtual.AfterListDeletion,
		},
	}
	if next, err := virtualBlockSource(&rich, value); err != nil || string(next) != source {
		return renderedEditor{}, false
	}
	rich.input.MoveTo(caret, false)
	rich.refreshVirtualBlock()
	return rich, true
}
func buildRenderedTarget(current *session.Document, index int, virtual *markdownview.VirtualBlock) (renderedEditor, bool) {
	source := current.Text()
	var parsed markdown.Document
	parsed.Parse(source)
	if index < 0 || index > len(parsed.Blocks) {
		return renderedEditor{}, false
	}
	if virtual != nil {
		return buildRenderedVirtualEditor(current, index, 0, virtual)
	}
	blocks := markdownedit.Parse([]byte(source))
	markdownview.NormalizeTasks(&parsed, blocks)
	mapping := markdownview.Mapping(&parsed, blocks)
	if index >= len(mapping) || mapping[index] < 0 {
		return renderedEditor{}, false
	}
	block := blocks[mapping[index]]
	return renderedEditor{
		active: true, index: index, sourceIndex: mapping[index], documentID: current.ID,
		source: source, block: block, input: text.NewEditor(block.Visible),
	}, true
}
