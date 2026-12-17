package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"markstack/internal/exporthtml"
	"markstack/internal/privatefile"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// A profile contains choices, never article text, filenames, template paths
// or image host credentials. Only names in the current library can be used.
type publicationSettings struct {
	Target                                  publication.Target
	PDFTemplate, HTMLTemplate, WordTemplate string
	Paper, Preset, BodyFont                 string
	BodyPt, Margin                          int
	Width                                   int
	Mode                                    int
	Theme                                   exporthtml.ClipboardTheme
}

var (
	publicationTargetsList = []publication.Target{publication.PDF, publication.DOCX, publication.HTML, publication.WeChat, publication.Zhihu}
	proofPapers            = []string{"A4", "Letter", "A5"}
	proofPresets           = []string{"standard", "compact", "tech", "academic", "official"}
	proofWidths            = []int{375, 768, 1100}
	proofSizes             = []int{0, 10, 11, 12, 14, 16}
	proofMargins           = []int{0, 12, 18, 22, 25, 30}
	proofFonts             = []string{"", "serif", "mono"}
	proofThemes            = []exporthtml.ClipboardTheme{exporthtml.ClipboardThemeWechatBlue, exporthtml.ClipboardThemeEditorial, exporthtml.ClipboardThemeClassic, exporthtml.ClipboardThemeDarkCode}
	profileLock            sync.Mutex
)

func cycleChoice[T comparable](choices []T, current T) T {
	return choices[(slices.Index(choices, current)+1)%len(choices)]
}

func defaultPublicationSettings(prefs session.Preferences) publicationSettings {
	lib := prefs.ExportTemplates
	s := publicationSettings{Target: publication.PDF, PDFTemplate: lib.Set("pdf").Active, WordTemplate: lib.Set("docx").Active, HTMLTemplate: lib.Set("html").Active, Paper: "A4", Preset: prefs.PDFPreset, BodyFont: prefs.BodyFont, Width: 375, Theme: exporthtml.ClipboardTheme(prefs.RichCopyTheme)}
	if !slices.Contains(proofPresets, s.Preset) {
		s.Preset = "standard"
	}
	if !slices.Contains(proofFonts, s.BodyFont) {
		s.BodyFont = ""
	}
	if s.Theme == "" || s.Theme == exporthtml.ClipboardThemeClassic {
		s.Theme = exporthtml.ClipboardThemeWechatBlue
	}
	return s
}

func (s publicationSettings) channel() bool {
	return s.Target == publication.WeChat || s.Target == publication.Zhihu
}

func (s *publicationSettings) templateName() *string {
	switch s.Target {
	case publication.PDF:
		return &s.PDFTemplate
	case publication.HTML:
		return &s.HTMLTemplate
	case publication.DOCX:
		return &s.WordTemplate
	}
	return nil
}

func (s publicationSettings) template(lib *session.ExportLibrary) session.ExportTemplate {
	name := s.templateName()
	if name == nil {
		return session.ExportTemplate{}
	}
	set := lib.Set(string(s.Target))
	set.Active = *name
	return set.Current()
}

func (s publicationSettings) valid() bool {
	return slices.Contains(publicationTargetsList, s.Target) && slices.Contains(proofPapers, s.Paper) &&
		slices.Contains(proofPresets, s.Preset) && slices.Contains(proofFonts, s.BodyFont) && slices.Contains(proofSizes, s.BodyPt) &&
		slices.Contains(proofMargins, s.Margin) && slices.Contains(proofWidths, s.Width) && slices.Contains(proofThemes, s.Theme) && s.Mode >= 0 && s.Mode < 3
}

func publicationProfileName(path string) string {
	return fmt.Sprintf("%x.json", sha256.Sum256([]byte(filepath.Clean(path))))
}

// File moves originate from the session after a successful filesystem rename.
// The profile contains no paths, so a folder move uses the pre-rename node list.
func movePublicationSettings(state *model, from, to string, nodes []workspace.Node) {
	if state.settingsStore == nil || from == "" || to == "" || from == to {
		return
	}
	dir, err := state.settingsStore.Directory()
	if err != nil {
		return
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), false)
	if err != nil {
		return
	}
	defer root.Close()
	profileLock.Lock()
	defer profileLock.Unlock()
	move := func(oldPath, newPath string) {
		oldName, newName := publicationProfileName(oldPath), publicationProfileName(newPath)
		if oldName == newName {
			return
		}
		data, err := privatefile.Read(root, oldName, 16<<10)
		var opts publicationSettings
		if err == nil && json.Unmarshal(data, &opts) == nil && opts.valid() {
			// A single rename keeps the old profile intact on failure.
			_ = root.Rename(oldName, newName)
		}
	}
	move(from, to)
	for _, node := range nodes {
		if !node.Dir && node.Path != from && hasPathPrefix(node.Path, from) {
			move(node.Path, rebasePrefixedPath(node.Path, from, to))
		}
	}
}

func loadPublicationSettings(state *model, d *session.Document) publicationSettings {
	defaults := defaultPublicationSettings(state.preferences)
	if d == nil || d.Path == "" || state.settingsStore == nil {
		return defaults
	}
	dir, err := state.settingsStore.Directory()
	if err != nil {
		return defaults
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), false)
	if err != nil {
		return defaults
	}
	defer root.Close()
	data, err := privatefile.Read(root, publicationProfileName(d.Path), 16<<10)
	var s publicationSettings
	if err != nil || json.Unmarshal(data, &s) != nil || !s.valid() {
		return defaults
	}
	target := s.Target
	for _, format := range []publication.Target{publication.PDF, publication.HTML, publication.DOCX} {
		s.Target = format
		*s.templateName() = s.template(state.preferences.ExportTemplates).Name
	}
	s.Target = target
	if d.Kind == workspace.RichHTMLKind && s.channel() {
		s.Target = publication.PDF
	}
	return s
}

func savePublicationSettings(state *model, d *session.Document, s publicationSettings) error {
	if d == nil || d.Path == "" || state.settingsStore == nil {
		return nil
	}
	if !s.valid() {
		return fmt.Errorf("invalid publication settings")
	}
	dir, err := state.settingsStore.Directory()
	if err != nil {
		return err
	}
	root, err := privatefile.OpenRoot(filepath.Join(dir, "publication"), true)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	profileLock.Lock()
	defer profileLock.Unlock()
	return privatefile.Replace(root, publicationProfileName(d.Path), data)
}
