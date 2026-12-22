package command

import (
	"markstack/internal/markdownedit"
)

type GutterUnit struct {
	Node, List markdownedit.Skeleton
}

func GutterUnitAt(snapshot *markdownedit.Snapshot, at int, maximumListLevel ...int) (GutterUnit, bool) {
	var unit GutterUnit
	found := false
	var visit func([]markdownedit.Skeleton, markdownedit.Skeleton)
	visit = func(nodes []markdownedit.Skeleton, list markdownedit.Skeleton) {
		for _, node := range nodes {
			if node.Kind == "List" {
				visit(node.Children, node)
				continue
			}
			if node.Kind == "ListItem" && node.Span.Start <= at && at < node.Span.End && (len(maximumListLevel) == 0 || list.Level <= maximumListLevel[0]) {
				unit, found = GutterUnit{Node: node, List: list}, true
			}
			visit(node.Children, list)
		}
	}
	visit(snapshot.Skeleton, markdownedit.Skeleton{})
	if !found {
		for _, node := range snapshot.Skeleton {
			if node.Kind != "List" && node.Span.Start <= at && at < node.Span.End {
				unit, found = GutterUnit{Node: node}, true
				break
			}
		}
	}
	return unit, found && unit.Node.Kind != string(markdownedit.FrontMatter)
}

func GutterDropTarget(snapshot *markdownedit.Snapshot, source, target GutterUnit, after bool) (BlockDropTarget, bool) {
	drop := BlockDropTarget{BeforeByte: target.Node.Span.Start}
	if target.Node.Kind == "ListItem" {
		if source.Node.Kind == "ListItem" {
			drop.ListSpan = target.List.Span
		} else if target.List.Level != 0 {
			return drop, false
		}
		if after {
			drop.BeforeByte = target.List.Span.End
			for _, sibling := range target.List.Children {
				if sibling.Kind == "ListItem" && sibling.Span.Start > target.Node.Span.Start {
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
			if sibling.Span.Start > target.Node.Span.Start {
				drop.BeforeByte = sibling.Span.Start
				break
			}
		}
	}
	return drop, true
}
