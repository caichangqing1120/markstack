package i18n

// LocaleResolver remembers the operating system locale and resolves the
// effective UI locale for a user preference. It replaces the shell's separate
// systemEnglish/systemLocale fields.
type LocaleResolver struct {
	SystemLocale  Locale
	SystemEnglish bool
}

// SetSystem records the resolved system locale.
func (r *LocaleResolver) SetSystem(locale Locale) { r.SystemLocale = locale }

// SetSystemEnglish records the legacy boolean system-English fallback.
func (r *LocaleResolver) SetSystemEnglish(english bool) { r.SystemEnglish = english }

// System returns the effective system locale, honoring the legacy flag.
func (r LocaleResolver) System() Locale {
	if r.SystemLocale != "" {
		return r.SystemLocale
	}
	if r.SystemEnglish {
		return English
	}
	return ""
}

// Resolve resolves preference against the recorded system locale with the same
// semantics as Resolve(preference, []string{string(system)}).
func (r LocaleResolver) Resolve(preference Locale) Locale {
	system := r.System()
	var preferred []string
	if system != "" {
		preferred = []string{string(system)}
	}
	return Resolve(preference, preferred)
}

// LanguageChoice is one selectable UI language row.
type LanguageChoice struct {
	Key     string
	Value   string
	Caption string
	Hint    string
}

const (
	LanguageKeySystem      = "system"
	LanguageKeySimplified  = "zh-CN"
	LanguageKeyTraditional = "zh-TW"
	LanguageKeyEnglish     = "en"
	LanguageKeyJapanese    = "ja"
	LanguageKeyKorean      = "ko"
)

// LanguageChoices builds the six UI language options in stable display order.
func LanguageChoices(local func(zh, en string) string) []LanguageChoice {
	hint := local("悬停或方向键预览，Enter 确认，Esc 撤销", "Hover or use arrow keys to preview; Enter applies, Esc reverts")
	return []LanguageChoice{
		{LanguageKeySystem, "system", local("跟随系统", "System"), hint},
		{LanguageKeySimplified, "zh-CN", "简体中文", "简体中文 · " + hint},
		{LanguageKeyTraditional, "zh-TW", "繁體中文", "繁體中文 · " + hint},
		{LanguageKeyEnglish, "en", "English", "English · " + hint},
		{LanguageKeyJapanese, "ja", "日本語", "日本語 · " + hint},
		{LanguageKeyKorean, "ko", "한국어", "한국어 · " + hint},
	}
}
