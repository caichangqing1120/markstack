package secrets

import (
	"errors"
	"maps"
	"testing"
)

func TestSecretReferenceCommitKeepsPreviousOnFailure(t *testing.T) {
	store := NewMemory()
	var committed map[string]string
	write := func(refs, _ map[string]string) error { committed = refs; return nil }
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "old"}, nil, nil, write); err != nil {
		t.Fatal(err)
	}
	previous := committed
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "new"}, previous, nil, func(map[string]string, map[string]string) error { return errors.New("disk failure") }); err == nil {
		t.Fatal("expected filesystem failure")
	}
	if values, err := ReadReferences(store, "ai", previous); err != nil || values["profile/a/apiKey"] != "old" {
		t.Fatalf("previous config lost credentials: %v", err)
	}
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "new"}, previous, nil, write); err != nil {
		t.Fatal(err)
	}
	if committed["profile/a/apiKey"] == previous["profile/a/apiKey"] {
		t.Fatal("changed value overwrote an immutable reference")
	}
	if values, err := ReadReferences(store, "ai", committed); err != nil || values["profile/a/apiKey"] != "new" {
		t.Fatalf("new config: %v", err)
	}
	if _, ok, err := store.Get(previous["profile/a/apiKey"]); err != nil || ok {
		t.Fatalf("obsolete key not removed: %v", err)
	}
}

func TestSecretReferencesCannotCrossProfileOrConfigKinds(t *testing.T) {
	store := NewMemory()
	var refs map[string]string
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "first"}, nil, nil, func(r, _ map[string]string) error { refs = r; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ kind, slot string }{{"ai", "profile/b/apiKey"}, {"imagehost", "profile/a/apiKey"}} {
		if _, err := ReadReferences(store, test.kind, map[string]string{test.slot: refs["profile/a/apiKey"]}); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("accepted mismatched reference: %v", err)
		}
	}
}

func TestCleanupJournalNeverDeletesBeforeDurableWriteAndCanRetry(t *testing.T) {
	store := NewMemory()
	var active map[string]string
	if err := WriteReferences(store, "ai", map[string]string{"main/apiKey": "original"}, nil, nil, func(refs, _ map[string]string) error { active = refs; return nil }); err != nil {
		t.Fatal(err)
	}
	diskFailure := errors.New("config write failed")
	if err := CleanupReferences(store, "ai", active, nil, func(map[string]string) error { return diskFailure }); !errors.Is(err, diskFailure) {
		t.Fatal(err)
	}
	if values, err := ReadReferences(store, "ai", active); err != nil || values["main/apiKey"] != "original" {
		t.Fatal("failed journal write deleted original credential")
	}
	var persisted map[string]string
	writes := 0
	err := CleanupReferences(store, "ai", active, nil, func(pending map[string]string) error {
		writes++
		if writes == 2 {
			return diskFailure
		}
		persisted = maps.Clone(pending)
		return nil
	})
	if !errors.Is(err, ErrCleanup) || len(persisted) != 1 {
		t.Fatalf("failed reduced journal write lost retry state: %v %v", persisted, err)
	}
	if err := CleanupReferences(store, "ai", nil, persisted, func(pending map[string]string) error { persisted = maps.Clone(pending); return nil }); err != nil || len(persisted) != 0 {
		t.Fatalf("retry of already-deleted refs failed: %v %v", persisted, err)
	}
}

func TestReferenceRotationAttemptsAllCleanupAfterFailure(t *testing.T) {
	store := &deleteFaultStore{Memory: NewMemory(), attempts: make(map[string]int)}
	var active map[string]string
	if err := WriteReferences(store, "ai", map[string]string{"one": "old1", "two": "old2"}, nil, nil, func(refs, _ map[string]string) error { active = refs; return nil }); err != nil {
		t.Fatal(err)
	}
	store.failKey = "*"
	if err := WriteReferences(store, "ai", map[string]string{"one": "new1", "two": "new2"}, active, nil, func(map[string]string, map[string]string) error { return nil }); !errors.Is(err, ErrCleanup) {
		t.Fatal(err)
	}
	for _, ref := range active {
		if store.attempts[ref] != 1 {
			t.Error("first cleanup failure prevented another deletion")
		}
	}
}

func TestReferenceRotationCommitsJournalOnlyOnceAndDeletesEachOldValueOnce(t *testing.T) {
	store := &deleteFaultStore{Memory: NewMemory(), attempts: make(map[string]int)}
	var active map[string]string
	if err := WriteReferences(store, "ai", map[string]string{"one": "old1", "two": "old2"}, nil, nil, func(refs, _ map[string]string) error { active = refs; return nil }); err != nil {
		t.Fatal(err)
	}
	writes := 0
	var pending map[string]string
	if err := WriteReferences(store, "ai", map[string]string{"one": "new1", "two": "new2"}, active, nil, func(refs, cleanup map[string]string) error {
		writes++
		pending = maps.Clone(cleanup)
		if writes == 1 && len(cleanup) != 2 {
			t.Error("first commit omitted durable cleanup refs")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if writes != 2 || len(pending) != 0 {
		t.Fatalf("rotation wrote %d configs, pending=%v", writes, pending)
	}
	for _, ref := range active {
		if store.attempts[ref] != 1 {
			t.Fatalf("old ref deleted %d times", store.attempts[ref])
		}
	}
}
