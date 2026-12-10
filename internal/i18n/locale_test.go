package i18n

import "testing"

func TestParseLocaleAndSystemPreferenceOrder(t *testing.T) {
	for raw, want := range map[string]Locale{
		"system": System, "zh": ZhCN, "zh_CN.UTF-8": ZhCN,
		"zh-Hans-HK": ZhCN, "zh-Hant-CN": ZhTW, "zh_TW": ZhTW,
		"zh-HK": ZhTW, "zh-MO": ZhTW, "zh-SG": ZhCN,
		"en-US": English, "ja-JP": Japanese, "ko_KR.UTF-8": Korean,
	} {
		if got, err := ParseLocale(raw); err != nil || got != want {
			t.Errorf("ParseLocale(%q)=%q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "fr-FR", "C", "POSIX", "bad\x00locale", "en-\x00", "ja-??", "zh--TW"} {
		if _, err := ParseLocale(raw); err == nil {
			t.Errorf("accepted unsupported locale %q", raw)
		}
	}
	for _, test := range []struct {
		preference Locale
		preferred  []string
		want       Locale
	}{
		{System, nil, ZhCN}, {System, []string{"C", "POSIX"}, ZhCN},
		{System, []string{"fr-FR"}, English},
		{System, []string{"fr-FR", "ja-JP", "zh-CN"}, Japanese},
		{System, []string{"zh-Hant-HK", "en"}, ZhTW},
		{System, []string{"ko-KR", "en"}, Korean},
		{English, []string{"zh-CN"}, English},
		{ZhCN, []string{"en"}, ZhCN},
	} {
		if got := Resolve(test.preference, test.preferred); got != test.want {
			t.Errorf("Resolve(%q,%q)=%q; want %q", test.preference, test.preferred, got, test.want)
		}
	}
}
