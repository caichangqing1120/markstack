package session

import (
	"errors"
	"unicode/utf8"

	"markstack/internal/i18n"
	"markstack/internal/workspace"
)

func (s *Session) VerifyMarkdownImagePaste(locale i18n.Locale, document *Document, start, end int) error {
	if document == nil || document != s.Current() || document.Kind != workspace.MarkdownKind {
		return errors.New(i18n.Legacy(locale, "当前文档不是 Markdown", "The current document is not Markdown"))
	}
	if document.Path == "" {
		return errors.New(i18n.Legacy(locale, "请先保存 Markdown 文件，再粘贴图片", "Save the Markdown file before pasting an image"))
	}
	source := document.Text()
	if start < 0 || end < start || end > len(source) || !utf8.ValidString(source[:start]) || !utf8.ValidString(source[:end]) {
		return errors.New(i18n.Legacy(locale, "图片插入位置无效", "Invalid image insertion position"))
	}
	if _, composing := document.Editor.Composition(); composing {
		return errors.New(i18n.Legacy(locale, "请先完成输入法组合，再粘贴图片", "Finish IME composition before pasting an image"))
	}
	return document.VerifyDisk()
}
