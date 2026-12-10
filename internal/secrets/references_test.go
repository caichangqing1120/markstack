package secrets

import (
	"errors"
	"testing"
)

func TestSecretReferenceCommitKeepsPreviousOnFailure(t *testing.T) {
	store := NewMemory()
	var committed map[string]string
	write := func(refs map[string]string) error { committed = refs; return nil }
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "old"}, nil, write); err != nil {
		t.Fatal(err)
	}
	previous := committed
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "new"}, previous, func(map[string]string) error { return errors.New("disk failure") }); err == nil {
		t.Fatal("expected filesystem failure")
	}
	if values, err := ReadReferences(store, "ai", previous); err != nil || values["profile/a/apiKey"] != "old" {
		t.Fatalf("previous config lost credentials: %v", err)
	}
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "new"}, previous, write); err != nil {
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
	if err := WriteReferences(store, "ai", map[string]string{"profile/a/apiKey": "first"}, nil, func(r map[string]string) error { refs = r; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ kind, slot string }{{"ai", "profile/b/apiKey"}, {"imagehost", "profile/a/apiKey"}} {
		if _, err := ReadReferences(store, test.kind, map[string]string{test.slot: refs["profile/a/apiKey"]}); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("accepted mismatched reference: %v", err)
		}
	}
}
