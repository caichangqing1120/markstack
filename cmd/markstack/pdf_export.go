package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/exportpdf"
	"markstack/internal/workspace"
)

func (state *model) exportActivePDF() {
	state.exportPDFWithPicker(app.SaveFile)
}

func (state *model) exportPDFWithPicker(pick func(app.SaveFileOptions) (string, error)) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind && current.Kind != workspace.RichHTMLKind {
		state.message = "当前文档不支持 PDF 导出"
		return
	}
	if state.documentComposing(current) {
		state.message = "请先完成输入法组合，再导出 PDF"
		return
	}
	if current.Path != "" {
		if err := current.VerifyDisk(); err != nil {
			state.message = err.Error()
			return
		}
	}
	font, err := loadPDFFont()
	if err != nil {
		state.message = err.Error()
		return
	}
	loadImage := func(relative string) ([]byte, error) {
		if current.Path == "" {
			return nil, os.ErrNotExist
		}
		return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), relative)
	}
	source := state.expandDocumentBytesForExport(current, []byte(current.Editor.CommittedString()))
	source = state.expandWorkspaceBibTeXForExport(current, source)
	serifFont, serifName := loadPDFSerifFont(state.preferences.PDFPreset, state.preferences.PDFDisableSystemSerif)
	options := exportpdf.Options{
		Title:             current.Title,
		Header:            state.preferences.PDFHeader,
		FooterPageNumbers: state.preferences.PDFFooter,
		IncludeTOC:        !state.preferences.HidePDFTOC,
		FallbackEmoji:     state.preferences.PDFEmojiFallback,
		Preset:            state.preferences.PDFPreset,
		CJKVisualSpacing:  state.preferences.CJKVisualSpacing,
		PunctCompression:  state.preferences.EffectivePunctCompression(),
		SerifFont:         serifFont,
	}
	var data []byte
	if current.Kind == workspace.RichHTMLKind {
		data, err = exportpdf.RenderRichHTMLWithOptions(source, loadImage, font, options)
	} else {
		data, err = exportpdf.RenderMarkdownWithOptions(source, loadImage, font, options)
	}
	if err != nil {
		msg := err.Error()
		if !state.preferences.PDFEmojiFallback && strings.Contains(msg, "PDF 导出不支持字符 U+1F") {
			msg += state.local("（可在 设置 -> PDF 导出 开启 Emoji 兼容替换）", " (enable Emoji fallback in Settings -> PDF Export)")
		}
		state.message = msg
		return
	}
	name := strings.TrimSuffix(current.Title, filepath.Ext(current.Title)) + ".pdf"
	path, err := pick(app.SaveFileOptions{Title: state.local("导出 PDF", "Export PDF"), SuggestedName: name, DefaultExtension: "pdf"})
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
	if err := workspace.WriteExportPDF(path, data); err != nil {
		errText := state.exportDestinationErrorText(err)
		state.message = errText
		state.showToast(errText, errText)
		return
	}
	if state.aux.diag != nil {
		state.aux.diag.IncExportPDF()
	}
	fontNote := ""
	if state.preferences.PDFPreset == "academic" || state.preferences.PDFPreset == "official" {
		if serifName != "" {
			fontNote = state.local("（正文："+serifName+"）", " (body: "+serifName+")")
		} else {
			fontNote = state.local("（正文：内置开源黑体）", " (body: bundled sans)")
		}
	}
	state.message = state.local("已导出 PDF: ", "Exported PDF: ") + filepath.Base(path) + fontNote
	state.showToast("已导出 PDF", "Exported PDF")
}

func loadPDFFont() ([]byte, error) {
	path := os.Getenv("MARKSTACK_PDF_FONT")
	if path == "" {
		return exportpdf.BundledFont()
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("PDF 字体不可用: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 32<<20 {
		return nil, errors.New("PDF 字体不是有效的 TrueType 文件")
	}
	return os.ReadFile(path)
}

func loadPDFSerifFont(preset string, disabled bool) ([]byte, string) {
	if disabled || (preset != "academic" && preset != "official") {
		return nil, ""
	}
	if os.Getenv("MARKSTACK_PDF_FONT") != "" {
		return nil, ""
	}
	serif, psName, ok := exportpdf.SystemSerifFontInfo()
	if !ok {
		return nil, ""
	}
	if psName == "" {
		psName = "SystemSerif"
	}
	return serif, psName
}
