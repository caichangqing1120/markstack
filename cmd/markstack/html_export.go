package main

import (
	"github.com/vivaui/viva/app"

	"markstack/internal/exporthtml"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) exportActiveHTML() {
	state.exportHTMLWithPicker(app.SaveFile)
}

func (state *model) exportHTMLWithPicker(pick func(app.SaveFileOptions) (string, error)) {
	runDocumentExport(state, pick, documentExportSpec{
		allowRichHTML:  true,
		expandBibTeX:   true,
		useVaultAssets: true,
		unsupportedMsg: state.local("当前文档不支持 HTML 导出", "Active document cannot be exported as HTML"),
		composingMsg:   state.local("请先完成输入法组合，再导出 HTML", "Finish IME composition before exporting HTML"),
		dialogTitle:    state.local("导出 HTML", "Export HTML"),
		defaultExt:     "html",
		toastRenderErr: true,
		nameSuffix:     ".html",
		successPrefix:  state.local("已导出 HTML: ", "Exported HTML: "),
		toastZH:        "已导出 HTML",
		toastEN:        "Exported HTML",
		render: func(current *session.Document, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			opts := htmlOutputOptions(state)
			template, loadErr := loadHTMLTemplate(state.preferences.ExportTemplates.Set("html").Current())
			if loadErr != nil {
				return nil, "", loadErr
			}
			opts.Template = template
			var (
				data []byte
				err  error
			)
			if current.Kind == workspace.RichHTMLKind {
				data, err = exporthtml.RenderRichHTMLWithOptions(source, loadImage, opts)
			} else {
				data, err = exporthtml.RenderMarkdownWithOptions(source, loadImage, opts)
			}
			return data, "", err
		},
		write: workspace.WriteExportHTML,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportHTML()
			}
		},
	})
}

func (state *renderedEditor) richComposing() bool {
	_, composing := state.input.Composition()
	return composing
}

func (state *richHTMLView) htmlComposing() bool {
	_, composing := state.input.Composition()
	return composing
}
