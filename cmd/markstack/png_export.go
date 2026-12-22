package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpng"
	"markstack/internal/session"
	"markstack/internal/themepack"
	"markstack/internal/workspace"
)

type pngExportSnapshot struct {
	theme *exporthtml.ThemeSnapshot
}

type shareCardExportSnapshot struct {
	theme    string
	title    string
	snapshot *exporthtml.ThemeSnapshot
}

func (state *model) exportActivePNG() {
	state.exportPNGWithPicker(vivaapp.SaveFile)
}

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
		snapshot: func(state *model, _ *session.Document) any {
			return pngExportSnapshot{theme: cloneThemeSnapshot(exportThemeSnapshot(state))}
		},
		render: func(_ context.Context, req directExportRequest, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			snap := req.payload.(pngExportSnapshot)
			res, err := exportpng.RenderMarkdownResultWithOptions(source, loadImage, exportpng.Options{Theme: cloneThemeSnapshot(snap.theme)})
			if err != nil {
				return nil, "", err
			}
			return res.PNG, pngTruncationNotice(req.local, res), nil
		},
		write: workspace.WriteExportPNGContext,
	})
}

func (state *model) activeShareCardTheme() string {
	if effectiveDarkMode(state) {
		return exportpng.ShareThemeDark
	}
	if themepack.CanonicalKey(state.preferences.ReadingTheme) == "amber" {
		return exportpng.ShareThemeParchment
	}
	return exportpng.ShareThemePaper
}

func (state *model) exportActiveShareCard() {
	state.exportShareCardWithPicker(vivaapp.SaveFile)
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
		snapshot: func(state *model, current *session.Document) any {
			baseTitle := strings.TrimSuffix(current.Title, filepath.Ext(current.Title))
			return shareCardExportSnapshot{
				theme:    state.activeShareCardTheme(),
				title:    baseTitle,
				snapshot: cloneThemeSnapshot(exportThemeSnapshot(state)),
			}
		},
		render: func(_ context.Context, req directExportRequest, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			snap := req.payload.(shareCardExportSnapshot)
			res, err := exportpng.RenderShareCardResult(source, loadImage, exportpng.ShareCardOptions{
				Theme:      snap.theme,
				Title:      snap.title,
				ShowFooter: true,
				Snapshot:   cloneThemeSnapshot(snap.snapshot),
			})
			if err != nil {
				return nil, "", err
			}
			return res.PNG, pngTruncationNotice(req.local, res), nil
		},
		write: workspace.WriteExportPNGContext,
	})
}

func pngTruncationNotice(local func(string, string) string, res exportpng.RenderResult) string {
	if !res.Truncated {
		return ""
	}
	return fmt.Sprintf(local("（内容过长，已截断至最大高度 %d px）", " (content truncated to max height %d px)"), int(exportpng.MaxLogicalHeight))
}
