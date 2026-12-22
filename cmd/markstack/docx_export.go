package main

import (
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) exportDOCXWithPicker(pick func(vivaapp.SaveFileOptions) (string, error)) {
	runDocumentExport(state, pick, documentExportSpec{
		allowRichHTML:  true,
		expandBibTeX:   true,
		useVaultAssets: true,
		unsupportedMsg: state.local("当前文档不支持 DOCX 导出", "Active document cannot be exported as DOCX"),
		composingMsg:   state.local("请先完成输入法组合，再导出 DOCX", "Finish IME composition before exporting DOCX"),
		dialogTitle:    state.local("导出 DOCX", "Export DOCX"),
		defaultExt:     "docx",
		toastRenderErr: true,
		nameSuffix:     ".docx",
		successPrefix:  state.local("已导出 DOCX: ", "Exported DOCX: "),
		toastZH:        "已导出 DOCX",
		toastEN:        "Exported DOCX",
		snapshot: func(state *model, _ *session.Document) publication.Renderer {
			return publication.DOCXExport{
				Theme:    publication.CloneTheme(exportThemeSnapshot(state)),
				Template: state.preferences.ExportTemplates.Set("docx").Current(),
			}.Render
		},
		write: workspace.WriteExportDOCXContext,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportDOCX()
			}
		},
	})
}
