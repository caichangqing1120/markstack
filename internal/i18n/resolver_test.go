package i18n

import "testing"

func TestH93LocaleResolverEquivalence(t *testing.T) {
	preferences := []Locale{System, ZhCN, ZhTW, English, Japanese, Korean}
	systems := []Locale{"", ZhCN, ZhTW, English, Japanese, Korean, "fr-FR"}
	for _, system := range systems {
		for _, preference := range preferences {
			resolver := LocaleResolver{SystemLocale: system}
			var preferred []string
			if system != "" {
				preferred = []string{string(system)}
			}
			want := Resolve(preference, preferred)
			if got := resolver.Resolve(preference); got != want {
				t.Fatalf("Resolve(%q, %v) = %q, resolver = %q", preference, preferred, want, got)
			}
		}
	}
	legacy := LocaleResolver{SystemEnglish: true}
	if legacy.Resolve(System) != English {
		t.Fatal("legacy SystemEnglish fallback failed")
	}
	explicit := LocaleResolver{SystemLocale: Japanese, SystemEnglish: true}
	if explicit.System() != Japanese {
		t.Fatal("explicit system locale must win over legacy flag")
	}
	choices := LanguageChoices(func(zh, en string) string {
		if zh != "" {
			return zh
		}
		return en
	})
	if len(choices) != 6 {
		t.Fatalf("choices = %d", len(choices))
	}
	wantKeys := []string{LanguageKeySystem, LanguageKeySimplified, LanguageKeyTraditional, LanguageKeyEnglish, LanguageKeyJapanese, LanguageKeyKorean}
	for i, want := range wantKeys {
		if choices[i].Key != want || choices[i].Value != want {
			t.Fatalf("choice %d = %+v, want key %q", i, choices[i], want)
		}
	}
	if choices[0].Caption != "跟随系统" || choices[2].Caption != "繁體中文" {
		t.Fatalf("captions = %+v", choices)
	}
}
