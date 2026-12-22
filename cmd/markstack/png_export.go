package main

import (
	"path/filepath"
	"strings"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) exportPNGWithPicker(pick func(vivaapp.SaveFileOptions) (string, error)) {
	runDocumentExport(state, pick, documentExportSpec{
		useVaultAssets: true,
		toastRenderErr: true,
		unsupportedMsg: state.local("当前文档不支持长图 PNG 导出", "Current document does not support PNG export"),
		composingMsg:   state.local("请先完成输入法组合，再导出长图 PNG", "Finish composing text before exporting PNG"),
		dialogTitle:    state.local("导出长图 (PNG)", "Export Long Image (PNG)"),
		defaultExt:     "png",
		nameSuffix:     ".png",
		successPrefix:  state.local("已导出长图: ", "Exported PNG: "),
		toastZH:        "已导出长图 PNG",
		toastEN:        "Exported PNG",
		snapshot: func(state *model, _ *session.Document) publication.Renderer {
			return publication.PNGExport{Theme: publication.CloneTheme(exportThemeSnapshot(state))}.Render
		},
		write: workspace.WriteExportPNGContext,
	})
}

func (state *model) exportShareCardWithPicker(pick func(vivaapp.SaveFileOptions) (string, error)) {
	runDocumentExport(state, pick, documentExportSpec{
		useVaultAssets: true,
		toastRenderErr: true,
		unsupportedMsg: state.local("当前文档不支持分享卡片导出", "Current document does not support share card export"),
		composingMsg:   state.local("请先完成输入法组合，再导出分享卡片", "Finish composing text before exporting share card"),
		dialogTitle:    state.local("导出分享卡片 (PNG)", "Export Share Card (PNG)"),
		defaultExt:     "png",
		nameSuffix:     "-card.png",
		successPrefix:  state.local("已导出分享卡片: ", "Exported Share Card: "),
		toastZH:        "已导出分享卡片 PNG",
		toastEN:        "Exported Share Card PNG",
		snapshot: func(state *model, current *session.Document) publication.Renderer {
			baseTitle := strings.TrimSuffix(current.Title, filepath.Ext(current.Title))
			return publication.ShareCardExport{
				Theme:    publication.ShareCardTheme(effectiveDarkMode(state), state.preferences.ReadingTheme),
				Title:    baseTitle,
				Snapshot: publication.CloneTheme(exportThemeSnapshot(state)),
			}.Render
		},
		write: workspace.WriteExportPNGContext,
	})
}
