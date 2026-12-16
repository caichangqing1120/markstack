package main

import (
	"github.com/vivaui/viva/app"

	"markstack/internal/exportdocx"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) exportActiveDOCX() {
	state.exportDOCXWithPicker(app.SaveFile)
}

func (state *model) exportDOCXWithPicker(pick func(app.SaveFileOptions) (string, error)) {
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
		render: func(current *session.Document, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			render := exportdocx.RenderMarkdownWithOptions
			if current.Kind == workspace.RichHTMLKind {
				render = exportdocx.RenderRichHTMLWithOptions
			}
			ref, err := loadWordTemplate(state.preferences.ExportTemplates.Set("docx").Current())
			if err != nil {
				return nil, "", err
			}
			data, err := render(source, loadImage, exportdocx.Options{Theme: exportThemeSnapshot(state), Reference: ref})
			return data, "", err
		},
		write: workspace.WriteExportDOCX,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportDOCX()
			}
		},
	})
}
