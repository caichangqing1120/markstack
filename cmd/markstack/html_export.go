package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/exporthtml"
	"markstack/internal/workspace"
)

func (state *model) exportActiveHTML() {
	state.exportHTMLWithPicker(app.SaveFile)
}

func (state *model) exportHTMLWithPicker(pick func(app.SaveFileOptions) (string, error)) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind && current.Kind != workspace.RichHTMLKind {
		state.message = state.local("当前文档不支持 HTML 导出", "Active document cannot be exported as HTML")
		return
	}
	if state.documentComposing(current) {
		state.message = state.local("请先完成输入法组合，再导出 HTML", "Finish IME composition before exporting HTML")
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
		return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	}
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	source = state.expandWorkspaceBibTeXForExport(current, source)
	var data []byte
	var err error
	opts := exporthtml.Options{
		BodyFont:         state.preferences.BodyFont,
		CJKVisualSpacing: state.preferences.CJKVisualSpacing,
		PunctCompression: state.preferences.EffectivePunctCompression(),
	}
	if current.Kind == workspace.RichHTMLKind {
		data, err = exporthtml.RenderRichHTMLWithOptions(source, loadImage, opts)
	} else {
		data, err = exporthtml.RenderMarkdownWithOptions(source, loadImage, opts)
	}
	if err != nil {
		state.message = err.Error()
		return
	}
	name := strings.TrimSuffix(current.Title, filepath.Ext(current.Title)) + ".html"
	path, err := pick(app.SaveFileOptions{Title: state.local("导出 HTML", "Export HTML"), SuggestedName: name, DefaultExtension: "html"})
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
	if err := workspace.WriteExportHTML(path, data); err != nil {
		errText := state.exportDestinationErrorText(err)
		state.message = errText
		state.showToast(errText, errText)
		return
	}
	if state.aux.diag != nil {
		state.aux.diag.IncExportHTML()
	}
	state.message = state.local("已导出 HTML: ", "Exported HTML: ") + filepath.Base(path)
	state.showToast("已导出 HTML", "Exported HTML")
}

func (state *model) exportDestinationErrorText(err error) string {
	if errors.Is(err, workspace.ErrConflict) {
		return state.local("无法覆盖该导出目标（目标不是普通文件或为符号链接）", "Cannot overwrite export target (not a regular file or is a symlink)")
	}
	return err.Error()
}

func (state *renderedEditor) richComposing() bool {
	_, composing := state.input.Composition()
	return composing
}

func (state *richHTMLView) htmlComposing() bool {
	_, composing := state.input.Composition()
	return composing
}
