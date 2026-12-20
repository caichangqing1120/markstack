package i18n

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// Some translations are adapted from MarkVerse d249fe9ec868aa35ea6f4d1c2f49a5b4351f84ef
// under the MIT license; see LICENSE.markverse. Other additions are development
// translations, not a claim of native-speaker review. No translation service is
// contacted at runtime.
//
//go:embed catalogs/*.json
var catalogFiles embed.FS

type legacyPair struct{ zh, english string }

type catalogStore struct {
	once     [len(catalogLocales)]sync.Once
	loaded   [len(catalogLocales)]atomic.Bool
	catalogs [len(catalogLocales)]map[string]string

	legacyOnce   sync.Once
	legacyLoaded atomic.Bool
	legacyKeys   map[legacyPair]string
}

var defaultStore catalogStore

func catalogIndex(locale Locale) int {
	switch locale {
	case ZhCN:
		return 0
	case ZhTW:
		return 1
	case English:
		return 2
	case Japanese:
		return 3
	case Korean:
		return 4
	default:
		return -1
	}
}

func (s *catalogStore) catalog(locale Locale) map[string]string {
	idx := catalogIndex(locale)
	if idx < 0 {
		return nil
	}
	s.once[idx].Do(func() {
		path := "catalogs/" + string(locale) + ".json"
		data, err := catalogFiles.ReadFile(path)
		if err != nil {
			panic(err)
		}
		entries, err := parseCatalog(data)
		if err != nil {
			panic(fmt.Errorf("i18n: %s: %w", path, err))
		}
		s.catalogs[idx] = entries
		s.loaded[idx].Store(true)
	})
	return s.catalogs[idx]
}

func (s *catalogStore) legacyIndex() map[legacyPair]string {
	s.legacyOnce.Do(func() {
		zh := s.catalog(ZhCN)
		en := s.catalog(English)
		legacy := make(map[legacyPair]string, len(zh))
		for key, zhText := range zh {
			if englishText, ok := en[key]; ok {
				pair := legacyPair{zhText, englishText}
				if previous, duplicate := legacy[pair]; duplicate {
					panic(fmt.Errorf("i18n: ambiguous legacy pair in %s and %s", previous, key))
				}
				legacy[pair] = key
			}
		}
		s.legacyKeys = legacy
		s.legacyLoaded.Store(true)
	})
	return s.legacyKeys
}

func (s *catalogStore) isLoaded(locale Locale) bool {
	idx := catalogIndex(locale)
	if idx < 0 {
		return false
	}
	return s.loaded[idx].Load()
}

func (s *catalogStore) loadedCount() int {
	count := 0
	for i := range s.loaded {
		if s.loaded[i].Load() {
			count++
		}
	}
	return count
}

func (s *catalogStore) text(locale Locale, key string, args ...any) string {
	var value string
	var ok bool
	if cat := s.catalog(locale); cat != nil {
		value, ok = cat[key]
	}
	if !ok && locale != English {
		value, ok = s.catalog(English)[key]
	}
	if !ok {
		return key
	}
	if len(args) != 0 {
		return fmt.Sprintf(value, args...)
	}
	return value
}

func (s *catalogStore) legacyKey(zh, english string) (string, bool) {
	key, ok := s.legacyIndex()[legacyPair{zh, english}]
	return key, ok
}

func (s *catalogStore) legacy(locale Locale, zh, english string) string {
	if locale == ZhCN {
		return zh
	}
	if locale == English {
		return english
	}
	if key, ok := s.legacyKey(zh, english); ok {
		return s.text(locale, key)
	}
	if locale == ZhTW || locale == System || locale == "" {
		return zh
	}
	return english
}

func loadAllCatalogs() map[Locale]map[string]string {
	all := make(map[Locale]map[string]string, len(catalogLocales))
	for _, locale := range catalogLocales {
		all[locale] = defaultStore.catalog(locale)
	}
	return all
}

func loadedCatalogCount() int {
	return defaultStore.loadedCount()
}

func parseCatalog(data []byte) (map[string]string, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("catalog is not UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, fmt.Errorf("catalog must be a JSON object")
	}
	entries := make(map[string]string)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key := token.(string) // JSON object member names are always strings.
		if _, duplicate := entries[key]; duplicate {
			return nil, fmt.Errorf("duplicate message key %q", key)
		}
		var value string
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("message %q has an empty key or value", key)
		}
		entries[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("catalog has trailing content")
	}
	return entries, nil
}

// Text looks up a stable message key before formatting its arguments. Missing
// translations use English while a catalog is being migrated; the coverage
// tests reject missing translations. An unknown key remains visible as its key.
func Text(locale Locale, key string, args ...any) string {
	return defaultStore.text(locale, key, args...)
}

// LegacyKey resolves an existing bilingual template to its stable message key.
// The index comes from the same Chinese and English catalogs that Text uses.
func LegacyKey(zh, english string) (string, bool) {
	return defaultStore.legacyKey(zh, english)
}

// Legacy supports existing local(zh, english) call sites during migration. New
// code should use Text with a stable key. It never tries to reverse-format a
// sentence that already contains a document title or another runtime value.
func Legacy(locale Locale, zh, english string) string {
	return defaultStore.legacy(locale, zh, english)
}
