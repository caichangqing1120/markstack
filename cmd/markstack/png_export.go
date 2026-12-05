package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/exportpng"
	"markstack/internal/workspace"
)

func (state *model) exportActivePNG() {
	state.exportPNGWithPicker(app.SaveFile)
}

func (state *model) exportPNGWithPicker(pick func(app.SaveFileOptions) (string, error)) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		state.message = state.local("当前文档不支持长图 PNG 导出", "Current document does not support PNG export")
		return
	}
	if state.documentComposing(current) {
		state.message = state.local("请先完成输入法组合，再导出长图 PNG", "Finish composing text before exporting PNG")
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
		return state.readDocumentOrVaultAsset(current, relative)
	}
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	data, err := exportpng.RenderMarkdown(source, loadImage)
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	name := strings.TrimSuffix(current.Title, filepath.Ext(current.Title)) + ".png"
	path, err := pick(app.SaveFileOptions{Title: state.local("导出长图 (PNG)", "Export Long Image (PNG)"), SuggestedName: name, DefaultExtension: "png"})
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
	if err := workspace.WriteExportPNG(path, data); err != nil {
		errText := state.exportDestinationErrorText(err)
		state.message = errText
		state.showToast(errText, errText)
		return
	}
	state.message = state.local("已导出长图: ", "Exported PNG: ") + filepath.Base(path)
	state.showToast(state.local("已导出长图 PNG", "Exported PNG"), "Exported PNG")
}

func (state *model) activeShareCardTheme() string {
	if state.dark {
		return exportpng.ShareThemeDark
	}
	if state.preferences.ReadingTheme == "parchment" {
		return exportpng.ShareThemeParchment
	}
	return exportpng.ShareThemePaper
}

func (state *model) exportActiveShareCard() {
	state.exportShareCardWithPicker(app.SaveFile)
}

func (state *model) exportShareCardWithPicker(pick func(app.SaveFileOptions) (string, error)) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		state.message = state.local("当前文档不支持分享卡片导出", "Current document does not support share card export")
		return
	}
	if state.documentComposing(current) {
		state.message = state.local("请先完成输入法组合，再导出分享卡片", "Finish composing text before exporting share card")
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
		return state.readDocumentOrVaultAsset(current, relative)
	}
	baseTitle := strings.TrimSuffix(current.Title, filepath.Ext(current.Title))
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	data, err := exportpng.RenderShareCard(source, loadImage, exportpng.ShareCardOptions{
		Theme:      state.activeShareCardTheme(),
		Title:      baseTitle,
		ShowFooter: true,
	})
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	name := baseTitle + "-card.png"
	path, err := pick(app.SaveFileOptions{Title: state.local("导出分享卡片 (PNG)", "Export Share Card (PNG)"), SuggestedName: name, DefaultExtension: "png"})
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
	if err := workspace.WriteExportPNG(path, data); err != nil {
		errText := state.exportDestinationErrorText(err)
		state.message = errText
		state.showToast(errText, errText)
		return
	}
	state.message = state.local("已导出分享卡片: ", "Exported Share Card: ") + filepath.Base(path)
	state.showToast(state.local("已导出分享卡片 PNG", "Exported Share Card PNG"), "Exported Share Card PNG")
}
