package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestH48DailyProgressObservePersistAndDayRollover(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "private")
	storePath := filepath.Join(dir, DailyProgressFileName)
	store := DailyProgressStore{Path: storePath}

	day1 := time.Date(2026, 12, 20, 9, 30, 0, 0, time.Local)
	day2 := time.Date(2026, 12, 21, 8, 15, 0, 0, time.Local)
	secretPath := filepath.Join(dir, "secret-novel-chapter-01.md")
	key := DailyDocKey(secretPath)
	if key == "" || strings.Contains(key, "secret-novel") {
		t.Fatalf("expected hashed key without plaintext path, got %q", key)
	}

	state, err := store.Load()
	if err != nil {
		t.Fatalf("Load initial: %v", err)
	}
	docNet, totalNet, changed := state.Observe(key, 1000, day1)
	if !changed || docNet != 0 || totalNet != 0 {
		t.Fatalf("first observe = (%d, %d, %v), want (0, 0, true)", docNet, totalNet, changed)
	}
	docNet, totalNet, changed = state.Observe(key, 1350, day1)
	if !changed || docNet != 350 || totalNet != 350 {
		t.Fatalf("second observe = (%d, %d, %v), want (350, 350, true)", docNet, totalNet, changed)
	}
	if err := store.Save(state); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Verify privacy: plaintext document path must never appear on disk.
	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "secret-novel") {
		t.Fatalf("daily-progress.json leaked plaintext path:\n%s", string(raw))
	}

	// Reload on same day preserves baseline and net delta.
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if reloaded.Date != "2026-12-20" || reloaded.DocNet(key) != 350 || reloaded.TotalNet() != 350 {
		t.Fatalf("reloaded state mismatch: %+v", reloaded)
	}

	// Next local calendar day resets baseline cleanly.
	docNet, totalNet, changed = reloaded.Observe(key, 1350, day2)
	if !changed || reloaded.Date != "2026-12-21" || docNet != 0 || totalNet != 0 {
		t.Fatalf("day2 rollover = (%d, %d, %v, date=%q), want (0, 0, true, 2026-12-21)", docNet, totalNet, changed, reloaded.Date)
	}
	docNet, totalNet, changed = reloaded.Observe(key, 1475, day2)
	if !changed || docNet != 125 || totalNet != 125 {
		t.Fatalf("day2 progress = (%d, %d, %v), want (125, 125, true)", docNet, totalNet, changed)
	}
}

func TestDailyProgressRejectsCorruptAndSymlink(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	corruptPath := filepath.Join(dir, DailyProgressFileName)
	if err := os.WriteFile(corruptPath, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	store := DailyProgressStore{Path: corruptPath}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptDailyProgress) {
		t.Fatalf("expected ErrCorruptDailyProgress, got %v", err)
	}

	linkDir := filepath.Join(base, "private-link")
	if err := os.Mkdir(linkDir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"date":"2026-12-20"}`), 0600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(linkDir, DailyProgressFileName)
	if err := os.Symlink(target, linkPath); err == nil {
		linkStore := DailyProgressStore{Path: linkPath}
		if _, err := linkStore.Load(); !errors.Is(err, ErrUnsafeDailyProgressPath) {
			t.Fatalf("expected ErrUnsafeDailyProgressPath for symlink, got %v", err)
		}
	}
}
