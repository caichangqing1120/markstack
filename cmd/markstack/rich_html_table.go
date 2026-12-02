package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/richedit"
	htmlcommand "markstack/internal/richedit/command"
)

func (state *model) navigateHTMLTable(reverse bool) gfx.EventResult {
	view := &state.html
	current := state.session.Current()
	if current == nil || !view.active || view.input == nil || view.blockIndex >= len(view.parsed.Blocks) {
		return gfx.EventResult{}
	}
	cell := view.parsed.Blocks[view.blockIndex]
	if cell.Kind != richedit.TableCell {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: htmlInputID}
	if _, composing := view.input.Composition(); composing {
		state.message = "请先完成输入法组合，再切换表格单元格"
		return result
	}
	if view.crossSelection != nil || view.blockedSelection || current.Text() != view.source {
		state.message = "当前 HTML 选区无法安全切换表格单元格"
		return result
	}
	direction := 1
	if reverse {
		direction = -1
	}
	for index := view.blockIndex + direction; index >= 0 && index < len(view.parsed.Blocks); index += direction {
		candidate := view.parsed.Blocks[index]
		if candidate.Kind != richedit.TableCell || candidate.TableStart != cell.TableStart {
			break
		}
		for leaf := range candidate.Leaves {
			leafIndex := leaf
			if reverse {
				leafIndex = len(candidate.Leaves) - 1 - leaf
			}
			if candidate.Leaves[leafIndex].Editable {
				state.message = ""
				return state.activateHTMLLeafAt(index, leafIndex)
			}
		}
	}
	if reverse {
		state.message = "已到表格起始单元格"
		return result
	}
	if err := state.applyHTMLCommand(htmlcommand.InsertTableRow([]byte(view.source), view.blockIndex, current.Newline())); err != nil {
		state.message = "此表格无法安全新增行；原文未改：" + err.Error()
	}
	return result
}
