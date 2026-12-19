package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/vivaui/viva/app"

	"markstack/internal/exportpdf"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) exportActivePDF() {
	state.exportPDFWithPicker(app.SaveFile)
}

func (state *model) exportPDFWithPicker(pick func(app.SaveFileOptions) (string, error)) {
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
		render: func(current *session.Document, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			font, err := loadPDFFont()
			if err != nil {
				return nil, "", err
			}
			options, serifName := buildPDFExportOptions(
				state.preferences,
				current.Title,
				!state.preferences.HidePDFTOC,
				state.preferences.PDFHeader,
				state.preferences.PDFFooter,
				state.preferences.PDFPreset,
			)
			options.Theme = exportThemeSnapshot(state)
			options.Template, err = loadPDFTemplate(state.preferences.ExportTemplates.Set("pdf").Current())
			if err != nil {
				return nil, "", err
			}
			var data []byte
			if current.Kind == workspace.RichHTMLKind {
				data, err = exportpdf.RenderRichHTMLWithOptions(source, loadImage, font, options)
			} else {
				data, err = exportpdf.RenderMarkdownWithOptions(source, loadImage, font, options)
			}
			if err != nil {
				return nil, "", errors.New(pdfErrorText(state, err))
			}
			fontNote := ""
			if state.preferences.PDFPreset == "academic" || state.preferences.PDFPreset == "official" {
				if serifName != "" {
					fontNote = fmt.Sprintf(state.local("（正文：%s）", " (body: %s)"), serifName)
				} else {
					fontNote = state.local("（正文：内置开源黑体）", " (body: bundled sans)")
				}
			}
			return data, fontNote, nil
		},
		write: workspace.WriteExportPDF,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportPDF()
			}
		},
	})
}

func unsupportedPDFCharacter(s *model, ch exportpdf.UnsupportedCharacter) string {
	return fmt.Sprintf(s.local("PDF 导出不支持字符 U+%04X", "PDF cannot display U+%04X"), rune(ch))
}

func pdfErrorText(s *model, err error) string {
	var ch exportpdf.UnsupportedCharacter
	if !errors.As(err, &ch) {
		return err.Error()
	}
	msg := unsupportedPDFCharacter(s, ch) + s.local("。可在「出版预览与检查」中选择「预览兼容版」", ". Choose Preview with labels in Publication preview.")
	if !s.preferences.PDFEmojiFallback && ch >= 0x1F000 && ch <= 0x1FAFF {
		msg += s.local("（可在 设置 -> PDF 导出 开启 Emoji 兼容替换）", " (enable Emoji fallback in Settings -> PDF Export)")
	}
	return msg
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
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := exportpdf.ValidatePrimaryFont(data); err != nil {
		return nil, err
	}
	return data, nil
}

func buildPDFExportOptions(prefs session.Preferences, title string, includeTOC, header, footer bool, preset string) (exportpdf.Options, string) {
	serifFont, serifName := loadPDFSerifFont(preset, prefs.PDFDisableSystemSerif)
	return exportpdf.Options{
		Title:             title,
		Header:            header,
		FooterPageNumbers: footer,
		IncludeTOC:        includeTOC,
		KeepWithFigures:   true,
		FallbackEmoji:     prefs.PDFEmojiFallback,
		Preset:            preset,
		CJKVisualSpacing:  prefs.CJKVisualSpacing,
		PunctCompression:  prefs.EffectivePunctCompression(),
		SerifFont:         serifFont,
	}, serifName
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
