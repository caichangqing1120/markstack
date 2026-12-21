package publication

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"

	"markstack/internal/exporthtml"
	"markstack/internal/session"
)

var (
	Targets      = []Target{PDF, DOCX, HTML, WeChat, Zhihu}
	ProofPapers  = []string{"A4", "Letter", "A5"}
	ProofPresets = []string{"standard", "compact", "tech", "academic", "official"}
	ProofWidths  = []int{375, 768, 1100}
	ProofSizes   = []int{0, 10, 11, 12, 14, 16}
	ProofMargins = []int{0, 12, 18, 22, 25, 30}
	ProofFonts   = []string{"", "serif", "mono"}
	ProofThemes  = []exporthtml.ClipboardTheme{exporthtml.ClipboardThemeWechatBlue, exporthtml.ClipboardThemeEditorial, exporthtml.ClipboardThemeClassic, exporthtml.ClipboardThemeDarkCode}
)

type Settings struct {
	Target                                  Target
	PDFTemplate, HTMLTemplate, WordTemplate string
	Paper, Preset, BodyFont                 string
	BodyPt, Margin                          int
	Width                                   int
	Mode                                    int
	Theme                                   exporthtml.ClipboardTheme
}

func CycleChoice[T comparable](choices []T, current T) T {
	return choices[(slices.Index(choices, current)+1)%len(choices)]
}

func DefaultSettings(prefs session.Preferences) Settings {
	lib := prefs.ExportTemplates
	s := Settings{Target: PDF, PDFTemplate: lib.Set("pdf").Active, WordTemplate: lib.Set("docx").Active, HTMLTemplate: lib.Set("html").Active, Paper: "A4", Preset: prefs.PDFPreset, BodyFont: prefs.BodyFont, Width: 375, Theme: exporthtml.ClipboardTheme(prefs.RichCopyTheme)}
	if !slices.Contains(ProofPresets, s.Preset) {
		s.Preset = "standard"
	}
	if !slices.Contains(ProofFonts, s.BodyFont) {
		s.BodyFont = ""
	}
	if s.Theme == "" || s.Theme == exporthtml.ClipboardThemeClassic {
		s.Theme = exporthtml.ClipboardThemeWechatBlue
	}
	return s
}

func (s Settings) Channel() bool {
	return s.Target == WeChat || s.Target == Zhihu
}

func (s *Settings) TemplateName() *string {
	switch s.Target {
	case PDF:
		return &s.PDFTemplate
	case HTML:
		return &s.HTMLTemplate
	case DOCX:
		return &s.WordTemplate
	}
	return nil
}

func (s Settings) Template(lib *session.ExportLibrary) session.ExportTemplate {
	name := s.TemplateName()
	if name == nil {
		return session.ExportTemplate{}
	}
	set := lib.Set(string(s.Target))
	set.Active = *name
	return set.Current()
}

func (s Settings) Valid() bool {
	return slices.Contains(Targets, s.Target) && slices.Contains(ProofPapers, s.Paper) &&
		slices.Contains(ProofPresets, s.Preset) && slices.Contains(ProofFonts, s.BodyFont) && slices.Contains(ProofSizes, s.BodyPt) &&
		slices.Contains(ProofMargins, s.Margin) && slices.Contains(ProofWidths, s.Width) && slices.Contains(ProofThemes, s.Theme) && s.Mode >= 0 && s.Mode < 3
}

func ProfileName(path string) string {
	return fmt.Sprintf("%x.json", sha256.Sum256([]byte(filepath.Clean(path))))
}
