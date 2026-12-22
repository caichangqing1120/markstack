package editproposal

import (
	"strings"

	"markstack/internal/i18n"
)

func (request ExportRequest) Summary(locale i18n.Locale) string {
	parts := []string{strings.ToUpper(request.Format)}
	if request.IncludeTOC {
		parts = append(parts, i18n.Legacy(locale, "含目录", "TOC"))
	}
	if request.ShowHeader {
		parts = append(parts, i18n.Legacy(locale, "含页眉", "header"))
	}
	if request.FooterPageNumbers {
		parts = append(parts, i18n.Legacy(locale, "含页码", "page numbers"))
	}
	if request.Preset != "" {
		parts = append(parts, request.Preset)
	}
	return strings.Join(parts, " · ")
}
