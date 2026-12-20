package i18n

import (
	"reflect"
	"strings"
	"testing"
)

func TestSingleCatalogServesStableKeysAndLegacyPairs(t *testing.T) {
	for locale, want := range map[Locale]string{ZhCN: "取消", ZhTW: "取消", English: "Cancel", Japanese: "キャンセル", Korean: "취소"} {
		if got := Text(locale, "common.cancel"); got != want {
			t.Errorf("%s stable key=%q, want %q", locale, got, want)
		}
		if got := Legacy(locale, "取消", "Cancel"); got != want {
			t.Errorf("%s legacy pair=%q, want %q", locale, got, want)
		}
	}
	if got := Text(Japanese, "status.selected", 3); got != "3件選択" {
		t.Fatalf("translation was not formatted after lookup: %q", got)
	}
	if key, ok := LegacyKey("已勾选 %d 项", "%d selected"); !ok || key != "status.selected" {
		t.Fatalf("legacy template key=%q, %t", key, ok)
	}
	if got := Text(Japanese, "missing.message"); got != "missing.message" {
		t.Fatalf("missing stable key was hidden: %q", got)
	}
	if got := Legacy(Japanese, "尚未迁移", "Not migrated"); got != "Not migrated" {
		t.Fatalf("migration fallback=%q", got)
	}
}

func TestCatalogCoverageAndPlaceholders(t *testing.T) {
	catalogs := loadAllCatalogs()
	for _, locale := range catalogLocales {
		if len(catalogs[locale]) != len(catalogs[English]) {
			t.Errorf("%s has %d keys; English has %d", locale, len(catalogs[locale]), len(catalogs[English]))
		}
		for key, base := range catalogs[English] {
			translated, ok := catalogs[locale][key]
			if !ok || strings.TrimSpace(translated) == "" {
				t.Errorf("%s missing translation: %s", locale, key)
				continue
			}
			want, err := formatSignature(base)
			if err != nil {
				t.Errorf("en %s: %v", key, err)
				continue
			}
			got, err := formatSignature(translated)
			if err != nil || !reflect.DeepEqual(want, got) {
				t.Errorf("%s %s placeholder signature=%v error=%v; want %v", locale, key, got, err, want)
			}
		}
	}
}

func TestNewLanguageCatalogsDoNotUseEnglishStandIns(t *testing.T) {
	catalogs := loadAllCatalogs()
	// Product names, repository names and protocol names are intentionally
	// literal. This small list is not a general allowance for English fallback.
	technical := map[string]bool{"MarkStack": true, "CNB": true, "GitHub": true, "S3 / OSS": true}
	for _, locale := range []Locale{ZhTW, Japanese, Korean} {
		for key, translated := range catalogs[locale] {
			english := catalogs[English][key]
			if translated != english || translated == catalogs[ZhCN][key] || technical[english] {
				continue
			}
			if strings.ContainsAny(english, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
				t.Errorf("%s %s still contains the English source instead of a translation: %q", locale, key, english)
			}
		}
	}
}

func TestCatalogParserRejectsDuplicateEmptyAndInvalidMessages(t *testing.T) {
	for _, data := range []string{`{"a":"one","a":"two"}`, `{"a":" "}`, `{"a":12}`, `{"a":"one"} {}`, "{\"a\":\"\xff\"}"} {
		if _, err := parseCatalog([]byte(data)); err == nil {
			t.Errorf("accepted invalid catalog %q", data)
		}
	}
}

func TestPrintfSignaturesAllowReorderingAndKeepArgumentTypes(t *testing.T) {
	for _, test := range []struct{ base, translated string }{
		{"%d in %s", "%[2]sに%[1]d件"},
		{"%02d:%.1f (%d%%)", "%[3]d%% / %[1]02d / %[2].1f"},
		{"%*.*f", "%[3]*.[2]*[1]f"},
	} {
		first, err := formatSignature(test.base)
		if err != nil {
			t.Fatal(err)
		}
		second, err := formatSignature(test.translated)
		if err != nil {
			t.Fatal(err)
		}
		// The last case deliberately exchanges the value and width arguments.
		if strings.Contains(test.base, "*") {
			if reflect.DeepEqual(first, second) {
				t.Fatal("width and value argument types were treated as equivalent")
			}
		} else if !reflect.DeepEqual(first, second) {
			t.Errorf("equivalent indexed formats differ: %v and %v", first, second)
		}
	}
	for _, bad := range []string{"%", "%[0]d", "%[x]d", "%[2]", "%!"} {
		if _, err := formatSignature(bad); err == nil {
			t.Errorf("accepted invalid format %q", bad)
		}
	}
}
