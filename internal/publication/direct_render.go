package publication

import (
	"context"
	"errors"
	"fmt"

	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exportpng"
	"markstack/internal/exporttemplate"
	"markstack/internal/session"
	"markstack/internal/themepack"
	"markstack/internal/workspace"
)

type DOCXExport struct {
	Theme    *exporthtml.ThemeSnapshot
	Template session.ExportTemplate
}

type HTMLExport struct {
	Opts     exporthtml.Options
	Template session.ExportTemplate
}

type PDFExport struct {
	Prefs       session.Preferences
	Theme       *exporthtml.ThemeSnapshot
	Template    session.ExportTemplate
	FontEnvPath string
}

func UnsupportedPDFCharacter(local func(string, string) string, ch exportpdf.UnsupportedCharacter) string {
	return fmt.Sprintf(local("PDF 导出不支持字符 U+%04X", "PDF cannot display U+%04X"), rune(ch))
}

func PDFErrorText(local func(string, string) string, emojiFallback bool, err error) string {
	var ch exportpdf.UnsupportedCharacter
	if !errors.As(err, &ch) {
		return err.Error()
	}
	msg := UnsupportedPDFCharacter(local, ch) + local("。可在「出版预览与检查」中选择「预览兼容版」", ". Choose Preview with labels in Publication preview.")
	if !emojiFallback && ch >= 0x1F000 && ch <= 0x1FAFF {
		msg += local("（可在 设置 -> PDF 导出 开启 Emoji 兼容替换）", " (enable Emoji fallback in Settings -> PDF Export)")
	}
	return msg
}

type PNGExport struct {
	Theme *exporthtml.ThemeSnapshot
}

type ShareCardExport struct {
	Theme    string
	Title    string
	Snapshot *exporthtml.ThemeSnapshot
}

func PNGTruncationNotice(local func(string, string) string, res exportpng.RenderResult) string {
	if !res.Truncated {
		return ""
	}
	return fmt.Sprintf(local("（内容过长，已截断至最大高度 %d px）", " (content truncated to max height %d px)"), int(exportpng.MaxLogicalHeight))
}

func ShareCardTheme(dark bool, readingTheme string) string {
	if dark {
		return exportpng.ShareThemeDark
	}
	if themepack.CanonicalKey(readingTheme) == "amber" {
		return exportpng.ShareThemeParchment
	}
	return exportpng.ShareThemePaper
}

func (snap HTMLExport) Render(_ context.Context, req DirectExport, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
	opts := snap.Opts
	opts.Theme = CloneTheme(opts.Theme)
	template, loadErr := exporttemplate.LoadHTMLTemplate(snap.Template)
	if loadErr != nil {
		return nil, "", loadErr
	}
	opts.Template = template
	var (
		data []byte
		err  error
	)
	if req.DocKind == workspace.RichHTMLKind {
		data, err = exporthtml.RenderRichHTMLWithOptions(source, loadImage, opts)
	} else {
		data, err = exporthtml.RenderMarkdownWithOptions(source, loadImage, opts)
	}
	return data, "", err
}

func (snap PDFExport) Render(_ context.Context, req DirectExport, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
	font, err := LoadPDFFontFromPath(snap.FontEnvPath)
	if err != nil {
		return nil, "", err
	}
	options, serifName := BuildPDFExportOptionsWithEnv(
		snap.Prefs,
		req.DocTitle,
		!snap.Prefs.HidePDFTOC,
		snap.Prefs.PDFHeader,
		snap.Prefs.PDFFooter,
		snap.Prefs.PDFPreset,
		snap.FontEnvPath,
	)
	options.Theme = CloneTheme(snap.Theme)
	options.Template, err = exporttemplate.LoadPDFTemplate(snap.Template)
	if err != nil {
		return nil, "", err
	}
	var data []byte
	if req.DocKind == workspace.RichHTMLKind {
		data, err = exportpdf.RenderRichHTMLWithOptions(source, loadImage, font, options)
	} else {
		data, err = exportpdf.RenderMarkdownWithOptions(source, loadImage, font, options)
	}
	if err != nil {
		return nil, "", errors.New(PDFErrorText(req.Local, snap.Prefs.PDFEmojiFallback, err))
	}
	fontNote := ""
	if snap.Prefs.PDFPreset == "academic" || snap.Prefs.PDFPreset == "official" {
		if serifName != "" {
			fontNote = fmt.Sprintf(req.Local("（正文：%s）", " (body: %s)"), serifName)
		} else {
			fontNote = req.Local("（正文：内置开源黑体）", " (body: bundled sans)")
		}
	}
	return data, fontNote, nil
}

func (snap DOCXExport) Render(_ context.Context, req DirectExport, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
	render := exportdocx.RenderMarkdownWithOptions
	if req.DocKind == workspace.RichHTMLKind {
		render = exportdocx.RenderRichHTMLWithOptions
	}
	ref, err := exporttemplate.LoadWordTemplate(snap.Template)
	if err != nil {
		return nil, "", err
	}
	data, err := render(source, loadImage, exportdocx.Options{Theme: CloneTheme(snap.Theme), Reference: ref, FooterPageNumbers: true})
	return data, "", err
}

func (snap PNGExport) Render(_ context.Context, req DirectExport, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
	res, err := exportpng.RenderMarkdownResultWithOptions(source, loadImage, exportpng.Options{Theme: CloneTheme(snap.Theme)})
	if err != nil {
		return nil, "", err
	}
	return res.PNG, PNGTruncationNotice(req.Local, res), nil
}

func (snap ShareCardExport) Render(_ context.Context, req DirectExport, source []byte, loadImage func(string) ([]byte, error)) ([]byte, string, error) {
	res, err := exportpng.RenderShareCardResult(source, loadImage, exportpng.ShareCardOptions{
		Theme:      snap.Theme,
		Title:      snap.Title,
		ShowFooter: true,
		Snapshot:   CloneTheme(snap.Snapshot),
	})
	if err != nil {
		return nil, "", err
	}
	return res.PNG, PNGTruncationNotice(req.Local, res), nil
}
