// Package i18n contains MarkStack's interface messages. It does not select the
// language of a document or change system preferences.
package i18n

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type Locale string

const (
	System   Locale = "system"
	ZhCN     Locale = "zh-CN"
	ZhTW     Locale = "zh-TW"
	English  Locale = "en"
	Japanese Locale = "ja"
	Korean   Locale = "ko"
)

var catalogLocales = [...]Locale{ZhCN, ZhTW, English, Japanese, Korean}

// ParseLocale accepts the supported BCP 47 language families and POSIX locale
// spellings. A Chinese script takes priority over its region.
func ParseLocale(raw string) (Locale, error) {
	name := localeName(raw)
	parts := strings.Split(name, "-")
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("i18n: invalid locale %q", raw)
	}
	for _, part := range parts {
		if part == "" || len(part) > 8 {
			return "", fmt.Errorf("i18n: invalid locale %q", raw)
		}
		for _, char := range part {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9') {
				return "", fmt.Errorf("i18n: invalid locale %q", raw)
			}
		}
	}
	switch parts[0] {
	case "system":
		if len(parts) == 1 {
			return System, nil
		}
	case "zh":
		for _, part := range parts[1:] {
			switch part {
			case "hans":
				return ZhCN, nil
			case "hant":
				return ZhTW, nil
			}
		}
		for _, part := range parts[1:] {
			if part == "tw" || part == "hk" || part == "mo" {
				return ZhTW, nil
			}
		}
		return ZhCN, nil
	case "en":
		return English, nil
	case "ja":
		return Japanese, nil
	case "ko":
		return Korean, nil
	}
	return "", fmt.Errorf("i18n: unsupported locale %q", raw)
}

func localeName(raw string) string {
	name := strings.TrimSpace(raw)
	if cut := strings.IndexAny(name, ".@"); cut >= 0 {
		name = name[:cut]
	}
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

// Resolve selects the first supported system language. With no reported
// language it keeps the Chinese-first default; other unsupported languages use
// English, as the old bilingual interface did.
func Resolve(preference Locale, preferred []string) Locale {
	if preference != System {
		for _, locale := range catalogLocales {
			if preference == locale {
				return locale
			}
		}
	}
	reported := false
	for _, raw := range preferred {
		name := localeName(raw)
		if name == "" || name == "c" || name == "posix" || name == "system" {
			continue
		}
		reported = true
		if locale, err := ParseLocale(raw); err == nil && locale != System {
			return locale
		}
	}
	if reported {
		return English
	}
	return ZhCN
}

func (locale Locale) Chinese() bool {
	return locale == ZhCN || locale == ZhTW
}

func (locale Locale) ExportTemplate(key string) string {
	return Text(locale, "ui.export.library."+key)
}
