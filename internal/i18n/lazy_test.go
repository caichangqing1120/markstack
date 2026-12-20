package i18n

import (
	"os"
	"os/exec"
	"sync"
	"testing"
)

func TestLazyCatalogStoreDecodesOnlyActiveLocale(t *testing.T) {
	var store catalogStore
	if got := store.loadedCount(); got != 0 {
		t.Fatalf("fresh catalogStore loadedCount = %d, want 0", got)
	}

	if got := store.text(ZhCN, "common.cancel"); got != "取消" {
		t.Fatalf("text(ZhCN, common.cancel) = %q, want 取消", got)
	}
	if got := store.legacy(ZhCN, "取消", "Cancel"); got != "取消" {
		t.Fatalf("legacy(ZhCN, registered) = %q, want 取消", got)
	}
	if got := store.legacy(ZhCN, "未注册词条", "Unregistered item"); got != "未注册词条" {
		t.Fatalf("legacy(ZhCN, unregistered) = %q, want 未注册词条", got)
	}
	if got := store.loadedCount(); got != 1 {
		t.Fatalf("after ZhCN Text+Legacy loadedCount = %d, want 1", got)
	}
	if !store.isLoaded(ZhCN) || store.isLoaded(English) || store.isLoaded(ZhTW) || store.isLoaded(Japanese) || store.isLoaded(Korean) {
		t.Fatalf("unexpected locales loaded after ZhCN only: zhCN=%v en=%v zhTW=%v ja=%v ko=%v",
			store.isLoaded(ZhCN), store.isLoaded(English), store.isLoaded(ZhTW), store.isLoaded(Japanese), store.isLoaded(Korean))
	}
	if store.legacyLoaded.Load() {
		t.Fatal("Legacy(ZhCN, ...) must short-circuit without building legacyIndex")
	}

	// English Legacy also short-circuits without decoding English JSON or building legacyIndex.
	if got := store.legacy(English, "取消", "Cancel"); got != "Cancel" {
		t.Fatalf("legacy(English, registered) = %q, want Cancel", got)
	}
	if got := store.legacy(English, "未注册词条", "Unregistered item"); got != "Unregistered item" {
		t.Fatalf("legacy(English, unregistered) = %q, want Unregistered item", got)
	}
	if got := store.loadedCount(); got != 1 || store.legacyLoaded.Load() {
		t.Fatalf("Legacy(English, ...) must short-circuit: loadedCount=%d legacyLoaded=%v", store.loadedCount(), store.legacyLoaded.Load())
	}

	// Accessing Japanese decodes Japanese on demand without decoding English.
	if got := store.text(Japanese, "common.cancel"); got != "キャンセル" {
		t.Fatalf("text(Japanese, common.cancel) = %q, want キャンセル", got)
	}
	if got := store.loadedCount(); got != 2 || !store.isLoaded(Japanese) || store.isLoaded(English) {
		t.Fatalf("after Japanese Text: loadedCount=%d ja=%v en=%v", store.loadedCount(), store.isLoaded(Japanese), store.isLoaded(English))
	}

	// Missing key in Japanese falls back to English and decodes English on demand.
	if got := store.text(Japanese, "missing.unknown.key"); got != "missing.unknown.key" {
		t.Fatalf("text(Japanese, missing) = %q", got)
	}
	if got := store.loadedCount(); got != 3 || !store.isLoaded(English) {
		t.Fatalf("after missing key fallback: loadedCount=%d en=%v", store.loadedCount(), store.isLoaded(English))
	}
}

func TestLegacySemanticsMatchOriginalImplementationForAllLocales(t *testing.T) {
	all := loadAllCatalogs()
	origLegacyKeys := make(map[legacyPair]string, len(all[ZhCN]))
	for key, zh := range all[ZhCN] {
		if en, ok := all[English][key]; ok {
			origLegacyKeys[legacyPair{zh, en}] = key
		}
	}
	origText := func(locale Locale, key string) string {
		if val, ok := all[locale][key]; ok {
			return val
		}
		if val, ok := all[English][key]; ok {
			return val
		}
		return key
	}
	origLegacy := func(locale Locale, zh, english string) string {
		if key, ok := origLegacyKeys[legacyPair{zh, english}]; ok {
			return origText(locale, key)
		}
		if locale == ZhCN || locale == ZhTW || locale == System || locale == "" {
			return zh
		}
		return english
	}

	var store catalogStore
	locales := []Locale{ZhCN, ZhTW, English, Japanese, Korean, System, Locale(""), Locale("fr")}

	// Check both registered catalog pairs and unregistered pairs across every locale.
	samples := []legacyPair{
		{"取消", "Cancel"},
		{"尚未迁移", "Not migrated"},
	}
	for key, zh := range all[ZhCN] {
		if en, ok := all[English][key]; ok {
			samples = append(samples, legacyPair{zh, en})
			if len(samples) >= 200 {
				break
			}
		}
	}

	for _, locale := range locales {
		for _, pair := range samples {
			want := origLegacy(locale, pair.zh, pair.english)
			got := store.legacy(locale, pair.zh, pair.english)
			if got != want {
				t.Fatalf("Legacy(%q, %q, %q) = %q, want %q", locale, pair.zh, pair.english, got, want)
			}
		}
	}

	// Explicitly verify System and "" fallback semantics (H59):
	// registered key -> English via Text(System/"", key), unregistered -> zh.
	var fresh catalogStore
	if got := fresh.legacy(System, "取消", "Cancel"); got != "Cancel" {
		t.Fatalf("Legacy(System, registered) = %q, want Cancel", got)
	}
	if !fresh.legacyLoaded.Load() {
		t.Fatal("Legacy(System, ...) must lazily build legacyIndex")
	}
	if got := fresh.legacy(System, "尚未迁移", "Not migrated"); got != "尚未迁移" {
		t.Fatalf("Legacy(System, unregistered) = %q, want 尚未迁移", got)
	}
	if got := fresh.legacy("", "取消", "Cancel"); got != "Cancel" {
		t.Fatalf("Legacy(\"\", registered) = %q, want Cancel", got)
	}
	if got := fresh.legacy("", "尚未迁移", "Not migrated"); got != "尚未迁移" {
		t.Fatalf("Legacy(\"\", unregistered) = %q, want 尚未迁移", got)
	}
}

func TestLazyCatalogStoreConcurrentAccess(t *testing.T) {
	var store catalogStore
	locales := []Locale{ZhCN, ZhTW, English, Japanese, Korean, System, ""}
	var wg sync.WaitGroup
	for g := range 12 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			loc := locales[id%len(locales)]
			for range 50 {
				_ = store.text(loc, "common.cancel")
				_ = store.legacy(loc, "取消", "Cancel")
				_ = store.legacy(loc, "尚未迁移", "Not migrated")
				_, _ = store.legacyKey("取消", "Cancel")
			}
		}(g)
	}
	wg.Wait()
	if got := store.loadedCount(); got != len(catalogLocales) {
		t.Fatalf("after concurrent access across all locales loadedCount = %d, want %d", got, len(catalogLocales))
	}
}

func TestPackageLevelLazyLoadingInFreshProcess(t *testing.T) {
	if os.Getenv("MARKSTACK_I18N_LAZY_SUBPROC") == "1" {
		if got := loadedCatalogCount(); got != 0 {
			t.Fatalf("at package init loadedCatalogCount = %d, want 0", got)
		}
		if got := Text(ZhCN, "common.cancel"); got != "取消" {
			t.Fatalf("Text(ZhCN) = %q", got)
		}
		if got := Legacy(ZhCN, "取消", "Cancel"); got != "取消" {
			t.Fatalf("Legacy(ZhCN) = %q", got)
		}
		if got := loadedCatalogCount(); got != 1 {
			t.Fatalf("after ZhCN Text+Legacy loadedCatalogCount = %d, want 1", got)
		}
		if got := Text(Japanese, "common.cancel"); got != "キャンセル" {
			t.Fatalf("Text(Japanese) = %q", got)
		}
		if got := loadedCatalogCount(); got != 2 {
			t.Fatalf("after Japanese Text loadedCatalogCount = %d, want 2", got)
		}
		if got := Legacy(System, "取消", "Cancel"); got != "Cancel" {
			t.Fatalf("Legacy(System, registered) = %q, want Cancel", got)
		}
		if got := loadedCatalogCount(); got != 3 {
			t.Fatalf("after Legacy(System) loadedCatalogCount = %d, want 3 (ZhCN+Japanese+English)", got)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestPackageLevelLazyLoadingInFreshProcess$", "-test.v")
	cmd.Env = append(os.Environ(), "MARKSTACK_I18N_LAZY_SUBPROC=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fresh process lazy check failed: %v\n%s", err, out)
	}
}
