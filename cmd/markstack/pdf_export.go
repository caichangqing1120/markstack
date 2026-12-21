package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type pdfExportSnapshot struct {
	prefs       session.Preferences
	theme       *exporthtml.ThemeSnapshot
	template    session.ExportTemplate
	fontEnvPath string
}

func (state *model) exportActivePDF() {
	state.exportPDFWithPicker(vivaapp.SaveFile)
}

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
		snapshot: func(state *model, _ *session.Document) any {
			prefs := state.preferences
			prefs.ExportTemplates = nil
			return pdfExportSnapshot{
				prefs:       prefs,
				theme:       cloneThemeSnapshot(exportThemeSnapshot(state)),
				template:    state.preferences.ExportTemplates.Set("pdf").Current(),
				fontEnvPath: os.Getenv("MARKSTACK_PDF_FONT"),
			}
		},
		render: func(_ context.Context, req directExportRequest, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
			snap := req.payload.(pdfExportSnapshot)
			font, err := loadPDFFontFromPath(snap.fontEnvPath)
			if err != nil {
				return nil, "", err
			}
			options, serifName := buildPDFExportOptionsWithEnv(
				snap.prefs,
				req.docTitle,
				!snap.prefs.HidePDFTOC,
				snap.prefs.PDFHeader,
				snap.prefs.PDFFooter,
				snap.prefs.PDFPreset,
				snap.fontEnvPath,
			)
			options.Theme = cloneThemeSnapshot(snap.theme)
			options.Template, err = exporttemplate.LoadPDFTemplate(snap.template)
			if err != nil {
				return nil, "", err
			}
			var data []byte
			if req.docKind == workspace.RichHTMLKind {
				data, err = exportpdf.RenderRichHTMLWithOptions(source, loadImage, font, options)
			} else {
				data, err = exportpdf.RenderMarkdownWithOptions(source, loadImage, font, options)
			}
			if err != nil {
				return nil, "", errors.New(pdfErrorTextWithLocal(req.local, snap.prefs.PDFEmojiFallback, err))
			}
			fontNote := ""
			if snap.prefs.PDFPreset == "academic" || snap.prefs.PDFPreset == "official" {
				if serifName != "" {
					fontNote = fmt.Sprintf(req.local("（正文：%s）", " (body: %s)"), serifName)
				} else {
					fontNote = req.local("（正文：内置开源黑体）", " (body: bundled sans)")
				}
			}
			return data, fontNote, nil
		},
		write: workspace.WriteExportPDFContext,
		onSuccess: func() {
			if state.aux.diag != nil {
				state.aux.diag.IncExportPDF()
			}
		},
	})
}

func unsupportedPDFCharacter(s *model, ch exportpdf.UnsupportedCharacter) string {
	return unsupportedPDFCharacterWithLocal(s.local, ch)
}

func unsupportedPDFCharacterWithLocal(local func(string, string) string, ch exportpdf.UnsupportedCharacter) string {
	return fmt.Sprintf(local("PDF 导出不支持字符 U+%04X", "PDF cannot display U+%04X"), rune(ch))
}

func pdfErrorText(s *model, err error) string {
	return pdfErrorTextWithLocal(s.local, s.preferences.PDFEmojiFallback, err)
}

func pdfErrorTextWithLocal(local func(string, string) string, emojiFallback bool, err error) string {
	var ch exportpdf.UnsupportedCharacter
	if !errors.As(err, &ch) {
		return err.Error()
	}
	msg := unsupportedPDFCharacterWithLocal(local, ch) + local("。可在「出版预览与检查」中选择「预览兼容版」", ". Choose Preview with labels in Publication preview.")
	if !emojiFallback && ch >= 0x1F000 && ch <= 0x1FAFF {
		msg += local("（可在 设置 -> PDF 导出 开启 Emoji 兼容替换）", " (enable Emoji fallback in Settings -> PDF Export)")
	}
	return msg
}

func loadPDFFont() ([]byte, error) {
	return loadPDFFontFromPath(os.Getenv("MARKSTACK_PDF_FONT"))
}

func loadPDFFontFromPath(path string) ([]byte, error) {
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
	return buildPDFExportOptionsWithEnv(prefs, title, includeTOC, header, footer, preset, os.Getenv("MARKSTACK_PDF_FONT"))
}

func buildPDFExportOptionsWithEnv(prefs session.Preferences, title string, includeTOC, header, footer bool, preset, fontEnvPath string) (exportpdf.Options, string) {
	serifFont, serifName := loadPDFSerifFontWithEnv(preset, prefs.PDFDisableSystemSerif, fontEnvPath)
	var boldFont []byte
	if fontEnvPath == "" {
		if sysBold, ok := exportpdf.SystemBoldFont(); ok {
			boldFont = sysBold
		}
	}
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
		BoldFont:          boldFont,
	}, serifName
}

func loadPDFSerifFont(preset string, disabled bool) ([]byte, string) {
	return loadPDFSerifFontWithEnv(preset, disabled, os.Getenv("MARKSTACK_PDF_FONT"))
}

func loadPDFSerifFontWithEnv(preset string, disabled bool, fontEnvPath string) ([]byte, string) {
	if disabled || (preset != "academic" && preset != "official") {
		return nil, ""
	}
	if fontEnvPath != "" {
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
