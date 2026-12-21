package main

import (
	"context"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/exporthtml"
	"markstack/internal/exporttemplate"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type htmlExportSnapshot struct {
	opts     exporthtml.Options
	template session.ExportTemplate
}

func (state *model) exportActiveHTML() {
	state.exportHTMLWithPicker(vivaapp.SaveFile)
}

func (state *model) exportHTMLWithPicker(pick func(vivaapp.SaveFileOptions) (string, error)) {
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
		snapshot: func(state *model, _ *session.Document) any {
			opts := htmlOutputOptions(state)
			opts.Theme = cloneThemeSnapshot(opts.Theme)
			return htmlExportSnapshot{
				opts:     opts,
				template: state.preferences.ExportTemplates.Set("html").Current(),
			}
		},
		render: func(_ context.Context, req directExportRequest, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			snap := req.payload.(htmlExportSnapshot)
			opts := snap.opts
			opts.Theme = cloneThemeSnapshot(opts.Theme)
			template, loadErr := exporttemplate.LoadHTMLTemplate(snap.template)
			if loadErr != nil {
				return nil, "", loadErr
			}
			opts.Template = template
			var (
				data []byte
				err  error
			)
			if req.docKind == workspace.RichHTMLKind {
				data, err = exporthtml.RenderRichHTMLWithOptions(source, loadImage, opts)
			} else {
				data, err = exporthtml.RenderMarkdownWithOptions(source, loadImage, opts)
			}
			return data, "", err
		},
		write: workspace.WriteExportHTMLContext,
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
