package i18n

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Some translations are adapted from MarkVerse d249fe9ec868aa35ea6f4d1c2f49a5b4351f84ef
// under the MIT license; see LICENSE.markverse. Other additions are development
// translations, not a claim of native-speaker review. No translation service is
// contacted at runtime.
//
//go:embed catalogs/*.json
var catalogFiles embed.FS

var catalogs, legacyKeys = loadCatalogs()

type legacyPair struct{ zh, english string }

func loadCatalogs() (map[Locale]map[string]string, map[legacyPair]string) {
	all := make(map[Locale]map[string]string, len(catalogLocales))
	for _, locale := range catalogLocales {
		path := "catalogs/" + string(locale) + ".json"
		data, err := catalogFiles.ReadFile(path)
		if err != nil {
			panic(err)
		}
		all[locale], err = parseCatalog(data)
		if err != nil {
			panic(fmt.Errorf("i18n: %s: %w", path, err))
		}
	}
	legacy := make(map[legacyPair]string, len(all[ZhCN]))
	for key, zh := range all[ZhCN] {
		if english, ok := all[English][key]; ok {
			pair := legacyPair{zh, english}
			if previous, duplicate := legacy[pair]; duplicate {
				panic(fmt.Errorf("i18n: ambiguous legacy pair in %s and %s", previous, key))
			}
			legacy[pair] = key
		}
	}
	return all, legacy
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
	value, ok := catalogs[locale][key]
	if !ok {
		value, ok = catalogs[English][key]
	}
	if !ok {
		return key
	}
	if len(args) != 0 {
		return fmt.Sprintf(value, args...)
	}
	return value
}

// LegacyKey resolves an existing bilingual template to its stable message key.
// The index comes from the same Chinese and English catalogs that Text uses.
func LegacyKey(zh, english string) (string, bool) {
	key, ok := legacyKeys[legacyPair{zh, english}]
	return key, ok
}

// Legacy supports existing local(zh, english) call sites during migration. New
// code should use Text with a stable key. It never tries to reverse-format a
// sentence that already contains a document title or another runtime value.
func Legacy(locale Locale, zh, english string) string {
	if key, ok := LegacyKey(zh, english); ok {
		return Text(locale, key)
	}
	if locale == ZhCN || locale == ZhTW || locale == System || locale == "" {
		return zh
	}
	return english
}
