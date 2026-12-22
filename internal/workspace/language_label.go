package workspace

import (
	"markstack/internal/i18n"
)

func CodeLanguageLabel(locale i18n.Locale, tag string) string {
	if tag == "" || NormalizeCodeLanguage(tag) == "plaintext" {
		return i18n.Legacy(locale, "纯文本", "Plain text")
	}
	return CodeLanguageDisplayName(tag)
}
