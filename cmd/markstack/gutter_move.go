package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type gutterSourceUnit struct {
	node, list markdownedit.Skeleton
}

func gutterUnitAt(snapshot *markdownedit.Snapshot, at int, maximumListLevel ...int) (gutterSourceUnit, bool) {
	var unit gutterSourceUnit
	found := false
	var visit func([]markdownedit.Skeleton, markdownedit.Skeleton)
	visit = func(nodes []markdownedit.Skeleton, list markdownedit.Skeleton) {
		for _, node := range nodes {
			if node.Kind == "List" {
				visit(node.Children, node)
				continue
			}
			if node.Kind == "ListItem" && node.Span.Start <= at && at < node.Span.End && (len(maximumListLevel) == 0 || list.Level <= maximumListLevel[0]) {
				unit, found = gutterSourceUnit{node: node, list: list}, true
			}
			visit(node.Children, list)
		}
	}
	visit(snapshot.Skeleton, markdownedit.Skeleton{})
	if !found {
		for _, node := range snapshot.Skeleton {
			if node.Kind != "List" && node.Span.Start <= at && at < node.Span.End {
				unit, found = gutterSourceUnit{node: node}, true
				break
			}
		}
	}
	return unit, found && unit.node.Kind != string(markdownedit.FrontMatter)
}

func gutterDropTarget(snapshot *markdownedit.Snapshot, source, target gutterSourceUnit, after bool) (command.BlockDropTarget, bool) {
	drop := command.BlockDropTarget{BeforeByte: target.node.Span.Start}
	if target.node.Kind == "ListItem" {
		if source.node.Kind == "ListItem" {
			drop.ListSpan = target.list.Span
		} else if target.list.Level != 0 {
			return drop, false
		}
		if after {
			drop.BeforeByte = target.list.Span.End
			for _, sibling := range target.list.Children {
				if sibling.Kind == "ListItem" && sibling.Span.Start > target.node.Span.Start {
					drop.BeforeByte = sibling.Span.Start
					break
				}
			}
		}
		return drop, true
	}
	if after {
		drop.BeforeByte = len(snapshot.Source)
		for _, sibling := range snapshot.Skeleton {
			if sibling.Span.Start > target.node.Span.Start {
				drop.BeforeByte = sibling.Span.Start
				break
			}
		}
	}
	return drop, true
}

func prepareGutterMove(state *model) (*session.Document, *markdownedit.Snapshot, bool) {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind || state.refuseComposingFormat() || !state.flushCardDraft() {
		return nil, nil, false
	}
	syncActiveRenderedEditorsForGutter(state, current)
	source := current.Text()
	state.parseEditableMarkdown(source)
	return current, markdownedit.ParseSnapshot([]byte(source)), true
}

func applyGutterMove(state *model, current *session.Document, source string, from int, drop command.BlockDropTarget) bool {
	move := command.MoveBlockUnit([]byte(source), from, drop, current.Newline())
	if move.Err != nil {
		state.message = move.Err.Error()
		return false
	}
	if len(move.SourceEdits) == 0 {
		return false
	}
	before := state.captureViewTarget(current).Selection
	if before.Validate(source) != nil {
		before = editing.TextSelection(from, from)
	}
	applyMarkdownCommandWithSelection(state, before, move, false)
	if current.Text() == source {
		return false
	}
	// A moved card must not retain an old code/table input. Its native caret and
	// history target remain in source coordinates until the user edits it again.
	state.rich, state.codeBlock, state.table = renderedEditor{}, codeBlockEditor{}, tableEditor{}
	state.selection = renderedSelection{}
	state.focusRequest = renderedModeID
	current.RememberViewTarget(state.captureViewTarget(current), false)
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	return true
}

func moveRenderedBlockBy(state *model, blockIdx, delta int) bool {
	current, snapshot, ok := prepareGutterMove(state)
	if !ok || blockIdx < 0 || blockIdx >= len(state.parsed.Blocks) || delta == 0 {
		return false
	}
	from := state.parsed.Blocks[blockIdx].Start
	source, ok := gutterUnitAt(snapshot, from)
	if !ok {
		return false
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	maximumListLevel := 0
	if source.node.Kind == "ListItem" {
		maximumListLevel = source.list.Level
	}
	for i := blockIdx + step; i >= 0 && i < len(state.parsed.Blocks); i += step {
		// Arrow actions cross a sibling's entire subtree. The immediately
		// preceding visual row can be its deepest child, not the sibling itself.
		target, valid := gutterUnitAt(snapshot, state.parsed.Blocks[i].Start, maximumListLevel)
		if !valid || target.node.Span.Start < source.node.Span.End && target.node.Span.End > source.node.Span.Start {
			continue
		}
		drop, valid := gutterDropTarget(snapshot, source, target, step > 0)
		if valid {
			return applyGutterMove(state, current, string(snapshot.Source), from, drop)
		}
	}
	return false
}

func reorderRenderedBlockTo(state *model, fromIdx, toIdx int) bool {
	current, snapshot, ok := prepareGutterMove(state)
	if !ok || fromIdx < 0 || fromIdx >= len(state.parsed.Blocks) || toIdx < 0 || toIdx >= len(state.parsed.Blocks) || fromIdx == toIdx {
		return false
	}
	from := state.parsed.Blocks[fromIdx].Start
	source, sourceOK := gutterUnitAt(snapshot, from)
	target, targetOK := gutterUnitAt(snapshot, state.parsed.Blocks[toIdx].Start)
	if !sourceOK || !targetOK {
		return false
	}
	drop, ok := gutterDropTarget(snapshot, source, target, toIdx > fromIdx)
	return ok && applyGutterMove(state, current, string(snapshot.Source), from, drop)
}

func (state *gutterState) cancelGutterDrag() {
	state.dragging, state.dragMoved = false, true
	state.dragBlock, state.dragTarget = -1, -1
	state.dragSource = ""
	state.dragSnapshot = nil
}

func paintGutterDragFeedback(state *model, canvas *gfx.Canvas, palette colors, clip ui.Rect, colX, colWidth, originY float32) {
	if !state.gutter.dragging || !state.gutter.dragMoved {
		return
	}
	current := state.session.Current()
	if current == nil || current.ID != state.gutter.dragDocumentID || current.Text() != state.gutter.dragSource {
		state.gutter.cancelGutterDrag()
		return
	}
	canvas.PushLayer(layerGutterMenu)
	defer canvas.PopLayer()
	if index := state.gutter.dragTarget; index >= 0 && index < len(state.preview.blocks) {
		block := state.preview.blocks[index]
		y := originY + block.top - 3
		if state.gutter.dragAfter {
			y = originY + block.top + block.height + 3
			if unit, ok := gutterUnitAt(state.gutter.dragSnapshot, state.parsed.Blocks[index].Start); ok {
				for i := index + 1; i < len(state.preview.blocks) && state.parsed.Blocks[i].Start < unit.node.Span.End; i++ {
					y = originY + state.preview.blocks[i].top + state.preview.blocks[i].height + 3
				}
			}
		}
		if y >= clip.Y && y <= clip.Bottom() {
			canvas.Rounded(ui.Rect{X: colX, Y: y, Width: colWidth, Height: 2}, 1, palette.accent)
		}
	}
	width := min(float32(280), max(120, colWidth-24))
	box := ui.Rect{X: min(max(clip.X+8, state.gutter.dragPoint.X+14), clip.Right()-width-8), Y: min(max(clip.Y+8, state.gutter.dragPoint.Y+14), clip.Bottom()-42), Width: width, Height: 34}
	paintPopoverSurface(canvas, palette, box)
	label := strings.TrimSpace(state.gutter.dragLabel)
	if label == "" {
		label = state.local("移动块", "Move block")
	}
	canvas.Label(ellipsize(canvas, label, box.Width-24, 12.5), box.Inset(gfx.Insets{Left: 12, Right: 12}), gfx.TextStyle{Size: 12.5, Color: palette.ink})
}
