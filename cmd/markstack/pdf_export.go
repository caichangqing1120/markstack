package main

import (
	"os"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) exportPDFWithPicker(pick func(vivaapp.SaveFileOptions) (string, error)) {
	runDocumentExport(state, pick, documentExportSpec{
		allowRichHTML:  true,
		expandBibTeX:   true,
		useVaultAssets: true,
		unsupportedMsg: state.local("当前文档不支持 PDF 导出", "Active document cannot be exported as PDF"),
		composingMsg:   state.local("请先完成输入法组合，再导出 PDF", "Finish IME composition before exporting PDF"),
		dialogTitle:    state.local("导出 PDF", "Export PDF"),
		defaultExt:     "pdf",
		toastRenderErr: true,
		nameSuffix:     ".pdf",
		successPrefix:  state.local("已导出 PDF: ", "Exported PDF: "),
		toastZH:        "已导出 PDF",
		toastEN:        "Exported PDF",
		snapshot: func(state *model, _ *session.Document) publication.Renderer {
			prefs := state.preferences
			prefs.ExportTemplates = nil
			return publication.PDFExport{
				Prefs:       prefs,
				Theme:       publication.CloneTheme(exportThemeSnapshot(state)),
				Template:    state.preferences.ExportTemplates.Set("pdf").Current(),
				FontEnvPath: os.Getenv("MARKSTACK_PDF_FONT"),
			}.Render
		},
		write: workspace.WriteExportPDFContext,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportPDF()
			}
		},
	})
}
