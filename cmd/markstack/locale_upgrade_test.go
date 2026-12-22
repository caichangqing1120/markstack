package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/editorcore"
	"markstack/internal/i18n"
	"markstack/internal/session"
)

func TestLocaleChangesCachedMetadataAndEditorAccessibility(t *testing.T) {
	source := "\ufeff---\r\ntitle: Example\r\n---\r\n\r\n# 示例\r\n\r\nUnchanged body.\r\n"
	state, driver, _, _ := fontSlotDriver(t, source)
	state.preferences.Language = "zh-CN"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	document := state.session.Current()
	before, dirty, selection := document.Text(), document.Dirty(), document.Editor.Selection()
	metadataLabel := func() string {
		for _, block := range state.preview.blocks {
			if block.card.metadata {
				return block.card.label
			}
		}
		t.Fatal("frontmatter card was not laid out")
		return ""
	}
	if label := metadataLabel(); !strings.Contains(label, "文档属性") {
		t.Fatalf("Chinese metadata label = %q", label)
	}
	state.preferences.Language = "en"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if label := metadataLabel(); label != "Properties" {
		t.Fatalf("cached card retained the old language: %q", label)
	}
	state.mode = editMode
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == sourceID {
			found = true
			if hit.Label != "Markdown source editor" {
				t.Fatalf("source accessibility label = %q", hit.Label)
			}
		}
	}
	if !found {
		t.Fatal("source editor accessibility hit is missing")
	}
	if label := largeFilePreviewLabel(state.local); !strings.HasPrefix(label, "Large file read-only view") {
		t.Fatalf("large file accessibility/status label = %q", label)
	}
	if document.Text() != before || document.Dirty() != dirty || document.Editor.Selection() != selection {
		t.Fatal("changing UI language altered source, dirty state, or selection")
	}
}

func localeSettingsFixture(t *testing.T) (*model, *app.Driver, session.PreferencesStore) {
	t.Helper()
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	prefs := state.preferences
	prefs.Language = "zh-CN"
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsGeneral)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	return state, driver, store
}

func moveToLocale(t *testing.T, driver *app.Driver, id gfx.ID) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			if err := driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("language option %v is not reachable", id)
}

func TestLocaleHoverWaitsOneSecondAndRestartsForEachOption(t *testing.T) {
	state, driver, _ := localeSettingsFixture(t)
	moveToLocale(t, driver, languageKoreanID)
	if state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("passing over a language immediately changed the interface")
	}
	if err := driver.Advance(999 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("hover preview started before one second")
	}
	moveToLocale(t, driver, languageJapaneseID)
	if err := driver.Advance(999 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("moving to another option reused the previous hover time")
	}
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if state.effectiveLocale() != i18n.Japanese || state.preferences.Language != "zh-CN" {
		t.Fatal("one-second hover did not preview without saving")
	}
}

func TestLocaleEscapeCancelsPendingHoverWithoutClosingSettings(t *testing.T) {
	state, driver, _ := localeSettingsFixture(t)
	moveToLocale(t, driver, languageKoreanID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.settingsOpen {
		t.Fatal("Escape on a language option closed settings instead of cancelling its preview")
	}
	if err := driver.Advance(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("cancelled hover activated later")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.settingsOpen {
		t.Fatal("a second Escape did not keep the normal settings dismissal")
	}
}

func TestLocaleFiveLanguagesAreReachableAndPersist(t *testing.T) {
	state, driver, store := localeSettingsFixture(t)
	for _, test := range []struct {
		id     gfx.ID
		locale string
		save   string
	}{
		{languageTraditionalID, "zh-TW", "儲存"},
		{languageEnglishID, "en", "Save"},
		{languageJapaneseID, "ja", "保存"},
		{languageKoreanID, "ko", "저장"},
		{languageChineseID, "zh-CN", "保存"},
	} {
		clickID(t, driver, test.id)
		if state.preferences.Language != test.locale || state.local("保存", "Save") != test.save {
			t.Fatalf("option %s did not reach its real translation: prefs=%s save=%q", test.locale, state.preferences.Language, state.local("保存", "Save"))
		}
		stored, err := store.Load()
		if err != nil || stored.Language != test.locale {
			t.Fatalf("locale %s was not persisted: %+v, %v", test.locale, stored, err)
		}
		if key := (menuBarController{state: state}).currentNativeMenuKey(); key.lang != test.locale {
			t.Fatalf("native menu cache language=%q, want %q", key.lang, test.locale)
		}
	}
}

func TestLocalePersistenceAndPreviewCancel(t *testing.T) {
	state, driver, store := localeSettingsFixture(t)
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	previous := syncNativeLocale
	nativeCalls := 0
	syncNativeLocale = func(string) { nativeCalls++ }
	t.Cleanup(func() { syncNativeLocale = previous })
	assertUnchanged := func() {
		t.Helper()
		after, err := os.ReadFile(store.Path)
		latest, statErr := os.Stat(store.Path)
		if err != nil || statErr != nil || !bytes.Equal(before, after) || !os.SameFile(info, latest) || nativeCalls != 0 {
			t.Fatalf("preview wrote settings/native locale: read=%v stat=%v nativeCalls=%d", err, statErr, nativeCalls)
		}
		if state.preferences.Language != "zh-CN" {
			t.Fatal("preview replaced the committed preference")
		}
	}
	moveToLocale(t, driver, languageKoreanID)
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if state.effectiveLocale() != i18n.Korean || state.local("保存", "Save") != "저장" {
		t.Fatal("hover did not preview the real Korean catalog")
	}
	if key := (menuBarController{state: state}).currentNativeMenuKey(); key.lang != "ko" {
		t.Fatalf("preview did not invalidate the native menu language: %q", key.lang)
	}
	assertUnchanged()
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.settingsOpen || state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("Escape did not cancel the preview while keeping settings open")
	}
	assertUnchanged()
	clickID(t, driver, languageChineseID)
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if state.effectiveLocale() != i18n.ZhTW {
		t.Fatal("arrow selection did not preview Traditional Chinese")
	}
	assertUnchanged()
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	stored, err := store.Load()
	if err != nil || stored.Language != "zh-TW" || nativeCalls != 1 {
		t.Fatalf("Enter did not commit exactly once: %+v err=%v native=%d", stored, err, nativeCalls)
	}
}

func TestLocalePreviewClosesAndChangesSectionWithoutPersisting(t *testing.T) {
	state, driver, store := localeSettingsFixture(t)
	moveToLocale(t, driver, languageJapaneseID)
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, settingsWritingID)
	if state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("leaving General kept a language preview")
	}
	clickID(t, driver, settingsGeneralID)
	moveToLocale(t, driver, languageKoreanID)
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	state.dismissSettings()
	if state.effectiveLocale() != i18n.ZhCN {
		t.Fatal("closing settings kept a language preview")
	}
	stored, err := store.Load()
	if err != nil || stored.Language != "zh-CN" {
		t.Fatalf("dismissed preview was saved: %+v %v", stored, err)
	}
}

func TestLocaleDetachedWindowsAndSmartPunctuationUseTheActualLanguage(t *testing.T) {
	state := newModel()
	state.preferences.Language = "system"
	state.chrome.locale.SetSystem(i18n.Japanese)
	child := newDetachedWindowModel(state)
	t.Cleanup(child.shutdownBackground)
	if child.effectiveLocale() != i18n.Japanese {
		t.Fatal("detached window lost the resolved system locale")
	}
	for _, locale := range []i18n.Locale{i18n.ZhCN, i18n.ZhTW, i18n.English, i18n.Japanese, i18n.Korean} {
		state.preferences.Language = string(locale)
		state.chrome.locale.SetSystemEnglish(true) // An explicit Chinese choice overrides an English OS.
		wantChinese := locale == i18n.ZhCN || locale == i18n.ZhTW
		if state.effectiveLocale().Chinese() != wantChinese {
			t.Fatalf("locale %s Chinese punctuation=%t", locale, state.effectiveLocale().Chinese())
		}
		// With no script-bearing text yet, punctuation uses the locale fallback.
		result := editorcore.TransformSmartPunct("..", ".", state.effectiveLocale().Chinese())
		want := "…"
		if wantChinese {
			want = "……"
		}
		if !result.Matched || result.Insert != want {
			t.Fatalf("locale %s used punctuation %q, want %q", locale, result.Insert, want)
		}
	}
}

func TestLocaleEscapeOnSavedLanguageClosesSettings(t *testing.T) {
	state, driver, _ := localeSettingsFixture(t)
	moveToLocale(t, driver, languageChineseID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.settingsOpen {
		t.Fatal("saved language hover swallowed Escape without a preview")
	}
}
