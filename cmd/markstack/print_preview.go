package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/publication"
	"markstack/internal/workspace"
)

const printPreviewPrefix = "markstack-print-"

func startPrintPreview(state *model) { printPreviewWithOpener(state, vivaapp.OpenPath) }

func printPreviewWithOpener(state *model, opener func(string) error) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind && current.Kind != workspace.RichHTMLKind {
		state.message = state.local("当前文档不支持打印预览", "Current document does not support print preview")
		return
	}
	if state.documentComposing(current) || !state.flushCardDraft() {
		state.message = state.local("请先完成输入法组合，再打印预览", "Finish IME composition before print preview")
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			showFeedback(state, feedbackError, err.Error(), err.Error())
			return
		}
	}
	source := publication.ExpandBibliography(state.session.Root, state.effectiveLocale(), current, state.session.ExpandDocumentBytesForExport(current, []byte(current.Editor.CommittedString())), state.preferences.PDFPreset)
	source, loadImage, err := prepareExportMedia(state, current, source)
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	font, err := publication.LoadPDFFont()
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	options, _ := publication.BuildPDFExportOptions(state.preferences, current.Title, !state.preferences.HidePDFTOC, state.preferences.PDFHeader, state.preferences.PDFFooter, state.preferences.PDFPreset)
	// Printing always uses publication paper and fonts, independently of screen appearance.
	options.Theme = nil
	options.Template, err = exporttemplate.LoadPDFTemplate(state.preferences.ExportTemplates.Set("pdf").Current())
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	render := exportpdf.RenderMarkdownWithOptions
	if current.Kind == workspace.RichHTMLKind {
		render = exportpdf.RenderRichHTMLWithOptions
	}
	data, err := render(source, loadImage, font, options)
	if err != nil {
		msg := publication.PDFErrorText(state.local, state.preferences.PDFEmojiFallback, err)
		showFeedback(state, feedbackError, msg, msg)
		return
	}
	directory, err := os.MkdirTemp("", printPreviewPrefix)
	if err != nil {
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	path := filepath.Join(directory, "print-preview.pdf")
	if err = os.WriteFile(path, data, 0600); err == nil && current.Path != "" {
		err = current.VerifyDisk()
	}
	if err == nil {
		err = opener(path)
	}
	if err != nil {
		cleanupErr := os.RemoveAll(directory)
		message := fmt.Sprintf(state.local("无法打开打印预览：%s", "Could not open print preview: %s"), errors.Join(err, cleanupErr))
		showFeedback(state, feedbackError, message, message)
		return
	}
	state.message = state.local("已打开系统 PDF 打印预览", "Opened PDF preview in the system viewer")
	showFeedback(state, feedbackSuccess, state.message, state.message)
}

func cleanupPrintPreviews() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), printPreviewPrefix) {
			continue
		}
		directory := filepath.Join(os.TempDir(), entry.Name())
		info, err := entry.Info()
		if err != nil || info.Mode().Perm()&0077 != 0 || time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		children, err := os.ReadDir(directory)
		if err != nil || len(children) != 1 || children[0].Name() != "print-preview.pdf" || !children[0].Type().IsRegular() {
			continue
		}
		_ = os.RemoveAll(directory)
	}
}
