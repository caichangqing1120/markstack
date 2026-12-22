package session

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/i18n"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownmedia"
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

func (document *Document) WriteClipboardImage(image []byte, ext string) error {
	_, err := markdownmedia.WriteLocalImageAsset(document.Path, document.SavedLocation(), image, ext)
	if errors.Is(err, workspace.ErrAssetContentConflict) {
		return errors.New("同名图片文件已存在，内容不同")
	}
	return err
}

// ImageInsertion is bound to the originating document and its exact source.
// Even an edit of equal length in the intervening time invalidates the plan.
type ImageInsertion struct {
	owner         *Document
	source        string
	before, after Range
	patches       []Patch
	Err           error
}

// ImageCommand prepares and size-checks the actual source patch before
// writing a clipboard asset. Rendered paste preserves paired markers.
func (d *Document) ImageCommand(start, end int, markup string, rendered bool) ImageInsertion {
	if d.ReadOnly() {
		return ImageInsertion{Err: workspace.ErrReadOnlyPreview}
	}
	if d.Composing() {
		return ImageInsertion{Err: ErrCompositionPending}
	}
	source := d.Text()
	before := editing.TextSelection(start, end)
	if end < start || start < 0 || end > len(source) ||
		start < len(source) && !utf8.RuneStart(source[start]) || end < len(source) && !utf8.RuneStart(source[end]) {
		return ImageInsertion{Err: workspace.ErrConflict}
	}
	var result command.Result
	if rendered {
		result = command.InsertMarkdown([]byte(source), before, markup, d.Newline())
	} else {
		result = command.Result{Patches: []command.Patch{{Start: start, End: end, Text: markup}}, Sel: editing.TextSelection(start+len(markup), start+len(markup))}
	}
	if result.Err != nil {
		return ImageInsertion{Err: result.Err}
	}
	next := command.Apply([]byte(source), result.Patches)
	if !d.FitsSavedSize(len(next)) {
		return ImageInsertion{Err: fmt.Errorf("插入图片后文档超过 %d MiB", workspace.MaxDocumentSize>>20)}
	}
	patches := make([]Patch, len(result.Patches))
	for i, p := range result.Patches {
		patches[i] = Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	return ImageInsertion{owner: d, source: source, patches: patches, before: editing.SourceRuneRange(source, before), after: editing.SourceRuneRange(string(next), result.Sel)}
}

func (d *Document) ApplyImageCommand(plan ImageInsertion) error {
	if plan.Err != nil {
		return plan.Err
	}
	if plan.owner != d || d.Text() != plan.source {
		return workspace.ErrConflict
	}
	return d.ApplyPatches(plan.patches, plan.before, plan.after)
}

func (d *Document) PasteLocalImage(start, end int, data []byte, ext string, rendered bool) error {
	markup := markdownmedia.ImageMarkup("图片", markdownmedia.LocalImageAssetPath(data, ext))
	plan := d.ImageCommand(start, end, markup, rendered)
	if plan.Err != nil {
		return plan.Err
	}
	if err := d.WriteClipboardImage(data, ext); err != nil {
		return err
	}
	if err := d.VerifyDisk(); err != nil {
		return err
	}
	return d.ApplyImageCommand(plan)
}
