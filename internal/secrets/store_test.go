package secrets

import (
	"errors"
	"strings"
	"testing"
)

func TestMemoryStoresExactValuesAndNamespaces(t *testing.T) {
	store := NewMemory()
	value := "中文\nline two\x00"
	if err := store.Set("profile/a", value); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := store.Get("profile/a"); err != nil || !ok || got != value {
		t.Fatalf("Get=%q,%v,%v", got, ok, err)
	}
	if _, ok, err := store.Get("profile/b"); err != nil || ok {
		t.Fatalf("different profile: %v,%v", ok, err)
	}
	if err := store.Delete("profile/a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get("profile/a"); err != nil || ok {
		t.Fatalf("deleted: %v,%v", ok, err)
	}
}

type faultStore struct {
	*Memory
	sets, gets       int
	failSet, failGet int
}

func (s *faultStore) Set(key, value string) error {
	s.sets++
	if s.sets == s.failSet {
		return ErrUnavailable
	}
	return s.Memory.Set(key, value)
}
func (s *faultStore) Get(key string) (string, bool, error) {
	s.gets++
	if s.gets == s.failGet {
		return "", false, ErrUnavailable
	}
	return s.Memory.Get(key)
}

func TestSecretChunkRecordsPreserveOldValueBeforeManifestCommit(t *testing.T) {
	for _, fail := range []struct{ set, get int }{{set: 1}, {set: 2}, {set: 3}, {get: 1}, {get: 2}, {get: 3}} {
		t.Run(string(rune('a'+fail.set*10+fail.get)), func(t *testing.T) {
			raw := &faultStore{Memory: NewMemory()}
			store := chunkStore{raw: raw}
			if err := store.Set("key", "original"); err != nil {
				t.Fatal(err)
			}
			raw.sets, raw.gets = 0, 0
			raw.failSet, raw.failGet = fail.set, fail.get
			if err := store.Set("key", strings.Repeat("中", 2000)); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("expected injected failure: %v", err)
			}
			raw.failSet, raw.failGet = 0, 0
			if got, ok, err := store.Get("key"); err != nil || !ok || got != "original" {
				t.Fatalf("old value invalidated: bytes=%d ok=%v err=%v", len(got), ok, err)
			}
		})
	}
}

func TestSecretChunkRecordsRoundTripNativeLimitAndReadbackFailure(t *testing.T) {
	raw := &faultStore{Memory: NewMemory()}
	store := chunkStore{raw: raw}
	for _, size := range []int{0, 2559, 2560, 2561, 4096, 32 << 10} {
		value := strings.Repeat("x", size)
		if err := store.Set("key", value); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := store.Get("key"); err != nil || !ok || got != value {
			t.Fatalf("size %d did not round trip: %v", size, err)
		}
		raw.Memory.mu.Lock()
		for _, record := range raw.Memory.values {
			if len(record) > 2560 {
				t.Fatal("native record exceeds CredentialBlob limit")
			}
		}
		raw.Memory.mu.Unlock()
	}
	// Both generations remain readable if reading the final manifest fails after
	// the native atomic write. Retrying resolves the committed generation.
	raw.gets, raw.sets = 0, 0
	raw.failGet = 3 // previous manifest, data verification, final manifest verification
	if err := store.Set("key", "retryable"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected readback failure: %v", err)
	}
	raw.failGet = 0
	if got, ok, err := store.Get("key"); err != nil || !ok || got != "retryable" {
		t.Fatalf("committed value cannot be retried: %q,%v,%v", got, ok, err)
	}
	if err := store.Delete("key"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get("key"); err != nil || ok {
		t.Fatalf("delete=%v,%v", ok, err)
	}
}

func TestChunkDamagedManifestCanBeReplacedOrDeleted(t *testing.T) {
	for _, value := range []string{"not-json", `{"v":1,"revision":"../bad","count":9999999}`} {
		raw := NewMemory()
		_ = raw.Set("key", value)
		store := chunkStore{raw: raw}
		if _, _, err := store.Get("key"); !errors.Is(err, ErrCorrupt) {
			t.Fatal("bad fixture")
		}
		if err := store.Set("key", "repaired"); err != nil {
			t.Errorf("Set cannot repair corrupt manifest: %v", err)
		}
		_ = raw.Set("key", value)
		if err := store.Delete("key"); err != nil {
			t.Errorf("Delete cannot repair corrupt manifest: %v", err)
		}
		if _, ok, _ := raw.Get("key"); ok {
			t.Error("damaged manifest remains")
		}
	}
}

type deleteFaultStore struct {
	*Memory
	failKey  string
	attempts map[string]int
}

func (store *deleteFaultStore) Delete(key string) error {
	store.attempts[key]++
	if key == store.failKey || store.failKey == "*" {
		return ErrDenied
	}
	return store.Memory.Delete(key)
}
func TestChunkDeleteRetriesRemainingRecordsAfterFailure(t *testing.T) {
	raw := &deleteFaultStore{Memory: NewMemory(), attempts: make(map[string]int)}
	store := chunkStore{raw: raw}
	if err := store.Set("key", strings.Repeat("secret", 1000)); err != nil {
		t.Fatal(err)
	}
	m, _, err := store.manifest("key")
	if err != nil {
		t.Fatal(err)
	}
	raw.failKey = chunkKey("key", m, 1)
	if err := store.Delete("key"); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, ok, _ := raw.Get("key"); !ok {
		t.Error("failed deletion discarded retry manifest")
	}
	raw.failKey = ""
	if err := store.Delete("key"); err != nil {
		t.Fatal(err)
	}
	for i := range m.Count {
		if _, ok, _ := raw.Get(chunkKey("key", m, i)); ok {
			t.Errorf("chunk %d leaked after retry", i)
		}
	}
	if _, ok, _ := raw.Get("key"); ok {
		t.Error("successful deletion kept manifest")
	}
}
