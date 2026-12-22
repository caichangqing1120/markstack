package command

import (
	"errors"

	"markstack/internal/i18n"
)

func ErrorText(locale i18n.Locale, err error) string {
	switch {
	case errors.Is(err, ErrInlineBoundary):
		return i18n.Legacy(locale, "此语法边界暂不支持此格式操作，原文未改", "This syntax boundary does not support this formatting operation; source unchanged")
	case errors.Is(err, ErrInvalidInlineColor):
		return i18n.Legacy(locale, "颜色值无效，原文未改", "Invalid color value; source unchanged")
	case errors.Is(err, ErrCellStructure):
		return i18n.Legacy(locale, "单元格输入改变了表格结构，原文未改", "Cell input would change the table structure; source unchanged")
	case errors.Is(err, ErrUnsafeLink):
		return i18n.Legacy(locale, "链接地址不安全，原文未改", "Unsafe link destination; source unchanged")
	default:
		return err.Error()
	}
}
