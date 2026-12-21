package main

import (
	"strings"

	"markstack/internal/aicontext"
	"markstack/internal/markdownedit"
)

func (ctrl aiController) aiPromptContext(target aiTarget) (string, []int) {
	current := ctrl.state.session.Current()
	if current == nil || current.ID != target.documentID {
		return "", nil
	}
	source := current.Editor.CommittedString()
	if target.start < 0 || target.end < target.start || target.end > len(source) {
		return "", nil
	}
	if target.start == target.end {
		return ctrl.state.local("插入位置", "Insertion point"), nil
	}
	kind := ctrl.state.local("多块选区", "Multiple blocks")
	options := []int{0, 1, 6, 5}
	for _, block := range markdownedit.Parse([]byte(source)) {
		if target.start < block.Start || target.end > block.End {
			continue
		}
		switch block.Kind {
		case markdownedit.Heading:
			kind = ctrl.state.local("标题", "Heading")
		case markdownedit.ListItem:
			kind = ctrl.state.local("列表项", "List item")
		case markdownedit.Table:
			kind = ctrl.state.local("表格", "Table")
			options = []int{7, 5, 3, 0}
		case markdownedit.FencedCode:
			kind = ctrl.state.local("代码块", "Code block")
			options = []int{7, 5, 3, 0}
		case markdownedit.Quote:
			kind = ctrl.state.local("引用", "Quote")
		default:
			kind = ctrl.state.local("段落", "Paragraph")
		}
		break
	}
	if target.end-target.start > 800 && options[0] == 0 {
		options = []int{1, 5, 7, 0}
	}
	var stack []aicontext.Heading
	for _, heading := range aicontext.ExtractHeadings(source) {
		if heading.Start > target.start {
			break
		}
		for len(stack) > 0 && stack[len(stack)-1].Level >= heading.Level {
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, heading)
	}
	var labels []string
	for _, heading := range stack {
		labels = append(labels, boundedProposalLabel(heading.Title))
	}
	labels = append(labels, kind)
	return strings.Join(labels, " › "), options
}
