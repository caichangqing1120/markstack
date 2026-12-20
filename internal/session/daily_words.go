package session

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	dailyProgressVersion  = 1
	maxDailyProgressBytes = 64 << 10
	maxDailyProgressDocs  = 256
	DailyProgressFileName = "daily-progress.json"
)

var (
	ErrCorruptDailyProgress    = errors.New("daily progress is corrupt")
	ErrUnsafeDailyProgressPath = errors.New("daily progress path is unsafe")
)

// DailyDocProgress stores one document's starting baseline and latest word count
// for the active local calendar day.
type DailyDocProgress struct {
	Baseline int `json:"baseline"`
	Current  int `json:"current"`
}

// DailyProgressState tracks per-document net word gains for a single local
// calendar date (YYYY-MM-DD). Document keys are privacy-preserving SHA-256 hex
// digests of canonical paths so no user file paths are persisted in plaintext.
type DailyProgressState struct {
	Version int                         `json:"version"`
	Date    string                      `json:"date"`
	Docs    map[string]DailyDocProgress `json:"docs,omitempty"`
}

// DailyDocKey returns the privacy-preserving SHA-256 hex key for a saved path.
// Returns "" for unsaved documents (empty path).
func DailyDocKey(docPath string) string {
	trimmed := strings.TrimSpace(docPath)
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])
}

// ResetIfNewDay clears previous days' baselines when the local calendar date
// advances to a new YYYY-MM-DD.
func (state *DailyProgressState) ResetIfNewDay(now time.Time) bool {
	if now.IsZero() {
		now = time.Now()
	}
	today := now.Local().Format("2006-01-02")
	if state.Date == today && state.Version == dailyProgressVersion {
		if state.Docs == nil {
			state.Docs = make(map[string]DailyDocProgress)
		}
		return false
	}
	state.Version = dailyProgressVersion
	state.Date = today
	state.Docs = make(map[string]DailyDocProgress)
	return true
}

// Observe records the current word count for docKey on today's local date.
// When docKey is seen for the first time today, Baseline is initialized to words.
// Returns (docNet, totalNet, changed).
func (state *DailyProgressState) Observe(docKey string, words int, now time.Time) (docNet, totalNet int, changed bool) {
	if words < 0 {
		words = 0
	}
	rolled := state.ResetIfNewDay(now)
	changed = rolled
	if docKey == "" {
		return 0, state.TotalNet(), changed
	}
	entry, exists := state.Docs[docKey]
	if !exists {
		if len(state.Docs) >= maxDailyProgressDocs {
			state.pruneExcess(maxDailyProgressDocs - 1)
		}
		entry = DailyDocProgress{Baseline: words, Current: words}
		state.Docs[docKey] = entry
		changed = true
	} else if entry.Current != words {
		entry.Current = words
		state.Docs[docKey] = entry
		changed = true
	}
	return entry.Current - entry.Baseline, state.TotalNet(), changed
}

// DocNet returns today's net word delta for docKey, or 0 if not observed today.
func (state DailyProgressState) DocNet(docKey string) int {
	entry, ok := state.Docs[docKey]
	if !ok {
		return 0
	}
	return entry.Current - entry.Baseline
}

// TotalNet returns today's cumulative net word delta across all tracked documents.
func (state DailyProgressState) TotalNet() int {
	total := 0
	for _, entry := range state.Docs {
		total += entry.Current - entry.Baseline
	}
	return total
}

func (state *DailyProgressState) pruneExcess(limit int) {
	if len(state.Docs) <= limit {
		return
	}
	keys := make([]string, 0, len(state.Docs))
	for k := range state.Docs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for len(state.Docs) > limit && len(keys) > 0 {
		delete(state.Docs, keys[0])
		keys = keys[1:]
	}
}

func validDailyProgress(state DailyProgressState) bool {
	if state.Version != dailyProgressVersion {
		return false
	}
	if state.Date != "" {
		if len(state.Date) != 10 {
			return false
		}
		if _, err := time.Parse("2006-01-02", state.Date); err != nil {
			return false
		}
	}
	if len(state.Docs) > maxDailyProgressDocs {
		return false
	}
	for k, v := range state.Docs {
		if len(k) == 0 || len(k) > 128 || !utf8.ValidString(k) || strings.ContainsRune(k, 0) {
			return false
		}
		if v.Baseline < 0 || v.Current < 0 {
			return false
		}
	}
	return true
}

// DailyProgressStore persists DailyProgressState in a private JSON file inside
// the user's configuration directory without touching preferences.json.
type DailyProgressStore struct{ Path string }

func (store DailyProgressStore) Load() (DailyProgressState, error) {
	root, name, err := store.openRoot(false)
	if err != nil || root == nil {
		return DailyProgressState{Version: dailyProgressVersion}, err
	}
	defer root.Close()
	return readDailyProgress(root, name)
}

func (store DailyProgressStore) Save(state DailyProgressState) error {
	if state.Version == 0 {
		state.Version = dailyProgressVersion
	}
	if !validDailyProgress(state) {
		return ErrCorruptDailyProgress
	}
	root, name, err := store.openRoot(true)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	if _, err := readDailyProgress(root, name); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil || len(data) > maxDailyProgressBytes {
		return ErrCorruptDailyProgress
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temporary := ".daily-progress-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) {
			return ErrUnsafeDailyProgressPath
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := root.Rename(temporary, name); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	return syncRecoveryDirectory(root)
}

func (store DailyProgressStore) openRoot(create bool) (*os.Root, string, error) {
	root, name, err := (RecoveryStore{Path: store.Path}).openRoot(create)
	if errors.Is(err, ErrUnsafeRecoveryPath) {
		return nil, "", ErrUnsafeDailyProgressPath
	}
	return root, name, err
}

func readDailyProgress(root *os.Root, name string) (DailyProgressState, error) {
	empty := DailyProgressState{Version: dailyProgressVersion}
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	if !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) {
		return empty, ErrUnsafeDailyProgressPath
	}
	if info.Size() > maxDailyProgressBytes {
		return empty, ErrCorruptDailyProgress
	}
	file, err := root.Open(name)
	if err != nil {
		return empty, fmt.Errorf("%w: %v", ErrUnsafeDailyProgressPath, err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return empty, ErrUnsafeDailyProgressPath
	}
	data, err := io.ReadAll(io.LimitReader(file, maxDailyProgressBytes+1))
	if err != nil {
		return empty, err
	}
	if len(data) > maxDailyProgressBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return empty, ErrCorruptDailyProgress
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state DailyProgressState
	if err := decoder.Decode(&state); err != nil || decoder.Decode(new(any)) != io.EOF {
		return empty, ErrCorruptDailyProgress
	}
	if !validDailyProgress(state) {
		return empty, ErrCorruptDailyProgress
	}
	if state.Docs == nil {
		state.Docs = make(map[string]DailyDocProgress)
	}
	return state, nil
}
