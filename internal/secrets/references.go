package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
)

func ValidMode(mode string) bool {
	return mode == "" || mode == ModeVault || mode == ModePrivate || mode == ModeSession
}

// ReadReferences resolves only keys belonging to the supplied config kind and
// logical credential slot. A copied local reference is never a portable secret.
func ReadReferences(store Store, kind string, refs map[string]string) (map[string]string, error) {
	values := make(map[string]string, len(refs))
	for _, slot := range slices.Sorted(maps.Keys(refs)) {
		ref := refs[slot]
		if !validReference(kind, slot, ref) {
			return values, ErrCorrupt
		}
		value, ok, err := store.Get(ref)
		if err != nil {
			return values, err
		}
		if !ok {
			return values, ErrMissing
		}
		values[slot] = value
	}
	return values, nil
}
func validReference(kind, slot, ref string) bool {
	prefix := kind + "/" + digest(slot) + "/"
	if !strings.HasPrefix(ref, prefix) || len(ref) != len(prefix)+32 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(ref, prefix))
	return err == nil
}

// WriteReferences prepares immutable credential versions, verifies each value,
// and only then calls write to replace the config atomically. Prepared versions
// remain on failure: a filesystem error can occur after rename, so deleting them
// could invalidate a config which already became visible. Old references stay
// valid until write has also verified the committed file.
func WriteReferences(store Store, kind string, values, previous map[string]string, write func(map[string]string) error) error {
	refs := make(map[string]string, len(values))
	// An inaccessible credential is different from an explicit empty input. Do
	// not silently drop its reference while a locked vault prevents deletion.
	for slot, old := range previous {
		if _, kept := values[slot]; kept {
			continue
		}
		if !validReference(kind, slot, old) {
			return ErrCorrupt
		}
		if _, ok, err := store.Get(old); err != nil {
			return err
		} else if !ok {
			return ErrMissing
		}
	}
	for _, slot := range slices.Sorted(maps.Keys(values)) {
		value := values[slot]
		if len(value) > MaxValueBytes {
			return ErrTooLarge
		}
		if old := previous[slot]; old != "" {
			if !validReference(kind, slot, old) {
				return ErrCorrupt
			}
			got, ok, err := store.Get(old)
			if err != nil {
				return err
			}
			if ok && got == value {
				refs[slot] = old
				continue
			}
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return ErrUnavailable
		}
		ref := kind + "/" + digest(slot) + "/" + hex.EncodeToString(nonce[:])
		if err := store.Set(ref, value); err != nil {
			return err
		}
		if got, ok, err := store.Get(ref); err != nil {
			return err
		} else if !ok || got != value {
			return ErrCorrupt
		}
		refs[slot] = ref
	}
	if err := write(refs); err != nil {
		return err
	}
	for slot, old := range previous {
		if old != refs[slot] && validReference(kind, slot, old) {
			if err := store.Delete(old); err != nil {
				// The new config is valid; report failed removal explicitly rather
				// than claiming that the old native credential was deleted.
				return errors.Join(ErrCleanup, err)
			}
		}
	}
	return nil
}
