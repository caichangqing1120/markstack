package main

import (
	"fmt"
	"os"
	"path/filepath"

	"markstack/internal/exporttemplate"
)

func checkTemplateOutput(state *model, output string) error {
	library := state.preferences.ExportTemplates
	if library == nil {
		return nil
	}
	info, _ := os.Stat(output)
	for _, format := range []string{"docx", "html", "pdf"} {
		for _, profile := range library.Set(format).Items {
			for _, file := range []string{profile.File, profile.CSSFile} {
				if file == "" {
					continue
				}
				if filepath.Clean(output) == filepath.Clean(file) || info != nil && exporttemplate.SameTemplateFile(info, file) {
					return fmt.Errorf("%s: %s", state.effectiveLocale().ExportTemplate("protect"), filepath.Base(file))
				}
			}
		}
	}
	return nil
}
