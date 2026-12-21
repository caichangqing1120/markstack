package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
)

type htmlLeafTarget struct {
	blockIndex, leafIndex int
	visibleStart          int
	value                 string
	segment               htmlTextSegment
}

type htmlCrossSelection struct {
	blockIndex int
	lastBlock  int
	firstLeaf  int
	start, end int
	visible    string
	source     string
	documentID int
}

func (view *richHTMLView) nativeTextState() vivaapp.TextState {
	native := vivaapp.TextStateOf(view.input)
	if native.Composing || view.crossSelection == nil || view.dragging || view.crossSelection.lastBlock >= len(view.parsed.Blocks) {
		return native
	}
	selection := view.crossSelection
	var value strings.Builder
	endByte := 0
	for index := selection.blockIndex; index <= selection.lastBlock; index++ {
		if index > selection.blockIndex {
			value.WriteByte('\n')
		}
		if index == selection.lastBlock {
			endByte = value.Len() + selection.end
		}
		value.WriteString(view.parsed.Blocks[index].Visible)
	}
	visible := value.String()
	return vivaapp.TextState{
		Value: visible,
		Selection: vivaapp.TextRange{
			Start: utf8.RuneCountInString(view.parsed.Blocks[selection.blockIndex].Visible[:selection.start]),
			End:   utf8.RuneCountInString(visible[:endByte]),
		},
	}
}

func (view *richHTMLView) visibleBeforeLeaf(blockIndex, leafIndex int) int {
	offset := 0
	for index := 0; index < leafIndex; index++ {
		offset += len(view.parsed.Blocks[blockIndex].Leaves[index].Visible)
	}
	return offset
}

func (view *richHTMLView) selectAcrossLeaf(point ui.Point) bool {
	if view.wrapCanvas == nil || view.blockIndex < 0 || view.blockIndex >= len(view.parsed.Blocks) {
		return false
	}
	for index := len(view.leafTargets) - 1; index >= 0; index-- {
		target := view.leafTargets[index]
		if !contains(target.segment.bounds, point) || target.blockIndex == view.blockIndex {
			continue
		}
		segment := target.segment
		value := target.value
		end := min(segment.end, len(value))
		extent := target.visibleStart + segment.start + htmlTextOffsetAt(view.wrapCanvas, value[segment.start:end], segment.style, point.X-segment.bounds.X)
		selection := &htmlCrossSelection{source: view.source, documentID: view.documentID}
		if target.blockIndex == view.blockIndex {
			block := view.parsed.Blocks[view.blockIndex]
			first, last := min(target.leafIndex, view.leafIndex), max(target.leafIndex, view.leafIndex)
			for leafIndex := first; leafIndex <= last; leafIndex++ {
				leaf := block.Leaves[leafIndex]
				if !leaf.Editable || leaf.ImageSource != "" {
					return false
				}
			}
			selection.blockIndex, selection.lastBlock = view.blockIndex, view.blockIndex
			selection.firstLeaf = first
			selection.start, selection.end = min(view.crossAnchor, extent), max(view.crossAnchor, extent)
			if selection.start == selection.end || selection.start < 0 || selection.end > len(block.Visible) || !utf8.ValidString(block.Visible[:selection.start]) || !utf8.ValidString(block.Visible[:selection.end]) {
				return false
			}
			selection.visible = block.Visible[selection.start:selection.end]
		} else {
			selection.blockIndex, selection.lastBlock = min(target.blockIndex, view.blockIndex), max(target.blockIndex, view.blockIndex)
			if !view.canSelectAcrossBlocks(selection.blockIndex, selection.lastBlock) {
				return false
			}
			selection.firstLeaf = 0
			if view.blockIndex < target.blockIndex {
				selection.start, selection.end = view.crossAnchor, extent
			} else {
				selection.start, selection.end = extent, view.crossAnchor
			}
			first := view.parsed.Blocks[selection.blockIndex]
			last := view.parsed.Blocks[selection.lastBlock]
			if selection.start < 0 || selection.start > len(first.Visible) || selection.end < 0 || selection.end > len(last.Visible) {
				return false
			}
			var visible strings.Builder
			visible.WriteString(first.Visible[selection.start:])
			for blockIndex := selection.blockIndex + 1; blockIndex < selection.lastBlock; blockIndex++ {
				visible.WriteByte('\n')
				visible.WriteString(view.parsed.Blocks[blockIndex].Visible)
			}
			visible.WriteByte('\n')
			visible.WriteString(last.Visible[:selection.end])
			selection.visible = visible.String()
		}
		view.crossSelection = selection
		return true
	}
	return false
}

func (view *richHTMLView) canSelectAcrossBlocks(first, last int) bool {
	if first < 0 || last >= len(view.parsed.Blocks) {
		return false
	}
	a := view.parsed.Blocks[first]
	z := view.parsed.Blocks[last]
	return htmlcommand.DeleteRange([]byte(view.source), first, len(a.Visible), last, 0, "\n").Err == nil && !z.ReadOnly
}
func (view *richHTMLView) fillCrossVisible() {
	s := view.crossSelection
	if s == nil {
		return
	}
	var out strings.Builder
	for i := s.blockIndex; i <= s.lastBlock; i++ {
		if i > s.blockIndex {
			out.WriteByte('\n')
		}
		b := view.parsed.Blocks[i]
		a, z := 0, len(b.Visible)
		if i == s.blockIndex {
			a = s.start
		}
		if i == s.lastBlock {
			z = s.end
		}
		out.WriteString(b.Visible[a:z])
	}
	s.visible = out.String()
}
func (state *model) applyHTMLCrossSelection(value string) error {
	v := &state.html
	s := v.crossSelection
	d := state.session.Current()
	if s == nil || d == nil || s.documentID != d.ID || s.source != d.Text() {
		return richedit.ErrStaleLeaf
	}
	r := htmlcommand.InsertHTMLMultiline([]byte(v.source), s.blockIndex, s.start, s.lastBlock, s.end, value, d.Newline())
	return state.applyHTMLCommand(r)
}
