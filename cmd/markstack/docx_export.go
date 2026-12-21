package main

import (
	"context"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exporttemplate"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type docxExportSnapshot struct {
	theme    *exporthtml.ThemeSnapshot
	template session.ExportTemplate
}

func (state *model) exportActiveDOCX() {
	state.exportDOCXWithPicker(vivaapp.SaveFile)
}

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
		snapshot: func(state *model, _ *session.Document) any {
			return docxExportSnapshot{
				theme:    cloneThemeSnapshot(exportThemeSnapshot(state)),
				template: state.preferences.ExportTemplates.Set("docx").Current(),
			}
		},
		render: func(_ context.Context, req directExportRequest, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			snap := req.payload.(docxExportSnapshot)
			render := exportdocx.RenderMarkdownWithOptions
			if req.docKind == workspace.RichHTMLKind {
				render = exportdocx.RenderRichHTMLWithOptions
			}
			ref, err := exporttemplate.LoadWordTemplate(snap.template)
			if err != nil {
				return nil, "", err
			}
			data, err := render(source, loadImage, exportdocx.Options{Theme: cloneThemeSnapshot(snap.theme), Reference: ref, FooterPageNumbers: true})
			return data, "", err
		},
		write: workspace.WriteExportDOCXContext,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportDOCX()
			}
		},
	})
}
