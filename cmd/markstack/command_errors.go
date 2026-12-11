package main

import (
	"errors"

	"markstack/internal/markdownedit/command"
)

func (state *model) commandErrorText(err error) string {
	switch {
	case errors.Is(err, command.ErrInlineBoundary):
		return state.local("此语法边界暂不支持此格式操作，原文未改", "This syntax boundary does not support this formatting operation; source unchanged")
	case errors.Is(err, command.ErrInvalidInlineColor):
		return state.local("颜色值无效，原文未改", "Invalid color value; source unchanged")
	case errors.Is(err, command.ErrCellStructure):
		return state.local("单元格输入改变了表格结构，原文未改", "Cell input would change the table structure; source unchanged")
	case errors.Is(err, command.ErrUnsafeLink):
		return state.local("链接地址不安全，原文未改", "Unsafe link destination; source unchanged")
	default:
		return err.Error()
	}
}
