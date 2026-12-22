package publication

import (
	"errors"
	"fmt"
	"os"

	"markstack/internal/exportpdf"
	"markstack/internal/session"
)

func LoadPDFFont() ([]byte, error) {
	return LoadPDFFontFromPath(os.Getenv("MARKSTACK_PDF_FONT"))
}

func LoadPDFFontFromPath(path string) ([]byte, error) {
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

func BuildPDFExportOptions(prefs session.Preferences, title string, includeTOC, header, footer bool, preset string) (exportpdf.Options, string) {
	return BuildPDFExportOptionsWithEnv(prefs, title, includeTOC, header, footer, preset, os.Getenv("MARKSTACK_PDF_FONT"))
}

func BuildPDFExportOptionsWithEnv(prefs session.Preferences, title string, includeTOC, header, footer bool, preset, fontEnvPath string) (exportpdf.Options, string) {
	serifFont, serifName := LoadPDFSerifFontWithEnv(preset, prefs.PDFDisableSystemSerif, fontEnvPath)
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

func LoadPDFSerifFont(preset string, disabled bool) ([]byte, string) {
	return LoadPDFSerifFontWithEnv(preset, disabled, os.Getenv("MARKSTACK_PDF_FONT"))
}

func LoadPDFSerifFontWithEnv(preset string, disabled bool, fontEnvPath string) ([]byte, string) {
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
