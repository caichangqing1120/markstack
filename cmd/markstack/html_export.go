package main

import (
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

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
		snapshot: func(state *model, _ *session.Document) publication.Renderer {
			opts := publication.HTMLOptions(&state.preferences, exportThemeSnapshot(state))
			opts.Theme = publication.CloneTheme(opts.Theme)
			return publication.HTMLExport{
				Opts:     opts,
				Template: state.preferences.ExportTemplates.Set("html").Current(),
			}.Render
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
