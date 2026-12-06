package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/exportdocx"
	"markstack/internal/workspace"
)

func (state *model) exportActiveDOCX() {
	state.exportDOCXWithPicker(app.SaveFile)
}

func (state *model) exportDOCXWithPicker(pick func(app.SaveFileOptions) (string, error)) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind && current.Kind != workspace.RichHTMLKind {
		state.message = state.local("当前文档不支持 DOCX 导出", "Active document cannot be exported as DOCX")
		return
	}
	if state.documentComposing(current) {
		state.message = state.local("请先完成输入法组合，再导出 DOCX", "Finish IME composition before exporting DOCX")
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			state.message = err.Error()
			return
		}
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	}
	render := exportdocx.RenderMarkdown
	if current.Kind == workspace.RichHTMLKind {
		render = exportdocx.RenderRichHTML
	}
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	source = state.expandWorkspaceBibTeXForExport(current, source)
	data, err := render(source, loadImage)
	if err != nil {
		state.message = err.Error()
		return
	}
	name := strings.TrimSuffix(current.Title, filepath.Ext(current.Title)) + ".docx"
	path, err := pick(app.SaveFileOptions{Title: state.local("导出 DOCX", "Export DOCX"), SuggestedName: name, DefaultExtension: "docx"})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			state.message = err.Error()
			return
		}
	}
	if err := workspace.WriteExportDOCX(path, data); err != nil {
		errText := state.exportDestinationErrorText(err)
		state.message = errText
		state.showToast(errText, errText)
		return
	}
	if state.aux.diag != nil {
		state.aux.diag.IncExportDOCX()
	}
	state.message = state.local("已导出 DOCX: ", "Exported DOCX: ") + filepath.Base(path)
	state.showToast("已导出 DOCX", "Exported DOCX")
}
