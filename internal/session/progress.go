package session

import (
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

var (
	dailyProgressMu    sync.Mutex
	dailyProgressCache = map[string]*dailyProgressEntry{}
)

type dailyProgressEntry struct {
	disk   DailyProgressState
	memory DailyProgressState
}

func FormatSignedWordDelta(delta int) string {
	if delta > 0 {
		return "+" + strconv.Itoa(delta)
	}
	return strconv.Itoa(delta)
}

func dailyProgressStorePath(settingsStore *PreferencesStore) string {
	if settingsStore != nil && settingsStore.Path != "" {
		return filepath.Join(filepath.Dir(settingsStore.Path), DailyProgressFileName)
	}
	if store, err := DefaultPreferencesStore(); err == nil && store.Path != "" {
		return filepath.Join(filepath.Dir(store.Path), DailyProgressFileName)
	}
	return ""
}

func ObserveDailyProgress(settingsStore *PreferencesStore, current *Document, proseWords int, now time.Time) int {
	if current == nil {
		return 0
	}
	storePath := dailyProgressStorePath(settingsStore)
	cacheKey := storePath
	if cacheKey == "" {
		cacheKey = "<memory>"
	}
	dailyProgressMu.Lock()
	defer dailyProgressMu.Unlock()

	entry := dailyProgressCache[cacheKey]
	if entry == nil {
		entry = &dailyProgressEntry{}
		if storePath != "" {
			if loaded, err := (DailyProgressStore{Path: storePath}).Load(); err == nil {
				entry.disk = loaded
			}
		}
		dailyProgressCache[cacheKey] = entry
	}
	if current.Path != "" {
		docKey := DailyDocKey(current.Path)
		docNet, _, changed := entry.disk.Observe(docKey, proseWords, now)
		if changed && storePath != "" {
			_ = (DailyProgressStore{Path: storePath}).Save(entry.disk)
		}
		return docNet
	}
	memKey := "untitled:" + strconv.Itoa(current.ID)
	docNet, _, _ := entry.memory.Observe(memKey, proseWords, now)
	return docNet
}
