package markdownmedia

import (
	"errors"
	"image"
	"os"

	"markstack/internal/i18n"
	"markstack/internal/imagecodec"
	"markstack/internal/workspace"
)

func AssetErrorText(locale i18n.Locale, err error) string {
	switch {
	case errors.Is(err, workspace.ErrImageSearchIncomplete):
		return i18n.Legacy(locale, "部分目录无法查完，请手动重连图片", "Search incomplete. Reconnect images manually.")
	case errors.Is(err, workspace.ErrConflict):
		return i18n.Legacy(locale, "文档或图片已变化，请重新检查", "Article or images changed. Check again.")
	case errors.Is(err, os.ErrNotExist):
		return i18n.Legacy(locale, "找不到图片，可重选或批量重连", "Image missing. Choose a replacement or reconnect a folder.")
	case errors.Is(err, workspace.ErrOutsideWorkspace):
		return i18n.Legacy(locale, "路径受保护或超出已授权目录", "Path protected or outside an authorized folder.")
	case errors.Is(err, image.ErrFormat):
		return i18n.Legacy(locale, "文件格式无效或不受支持", "Invalid or unsupported image format.")
	case errors.Is(err, workspace.ErrAssetTooLarge), errors.Is(err, imagecodec.ErrTooLarge):
		return i18n.Legacy(locale, "图片或便携包超出大小限制", "Image or package exceeds the size limit.")
	case errors.Is(err, imagecodec.ErrUnsafeSVG):
		return i18n.Legacy(locale, "SVG 含活动内容或外部引用", "SVG contains active content or external references.")
	case errors.Is(err, workspace.ErrAssetContentConflict):
		return i18n.Legacy(locale, "目标图片已存在且内容不同", "A different image already exists at the destination.")
	}
	return err.Error()
}
