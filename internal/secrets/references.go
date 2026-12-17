package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
// valid until write has also verified the committed file and pending cleanup refs.
// One reduced-journal write follows successful cleanup; failures remain retryable.
func WriteReferences(store Store, kind string, values, previous, pending map[string]string, write func(map[string]string, map[string]string) error) error {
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
	obsolete := make(map[string]string)
	for slot, old := range previous {
		if old != refs[slot] {
			obsolete[slot] = old
		}
	}
	return CleanupReferences(store, kind, obsolete, pending, func(cleanup map[string]string) error { return write(refs, cleanup) })
}

// CleanupReferences journals obsolete refs before attempting deletion. Successful
// deletions may be retried safely if saving the reduced journal fails.
func CleanupReferences(store Store, kind string, previous, pending map[string]string, write func(map[string]string) error) error {
	pending = maps.Clone(pending)
	if pending == nil {
		pending = make(map[string]string)
	}
	for slot, ref := range previous {
		pending[ref] = slot
	}
	for ref, slot := range pending {
		if !validReference(kind, slot, ref) {
			return ErrCorrupt
		}
	}
	if err := write(pending); err != nil {
		return err
	}
	remaining := maps.Clone(pending)
	var failure error
	for _, ref := range slices.Sorted(maps.Keys(pending)) {
		if err := store.Delete(ref); err != nil {
			failure = errors.Join(failure, err)
		} else {
			delete(remaining, ref)
		}
	}
	if !maps.Equal(pending, remaining) {
		if err := write(remaining); err != nil {
			failure = errors.Join(failure, err)
		}
	}
	if failure != nil {
		return errors.Join(ErrCleanup, failure)
	}
	return nil
}

// StoredReferences is what the stored configuration raw names: its
// references by slot and its cleanup journal by reference. It reads only
// those two fields, so a file that no longer decodes as a configuration
// still gives up the credentials it owns. References that do not belong to
// kind and their slot are left out.
func StoredReferences(kind string, raw []byte) (refs, cleanup map[string]string) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, nil
	}
	refs, cleanup = make(map[string]string), make(map[string]string)
	for name, field := range fields {
		var entries map[string]string
		switch {
		case strings.EqualFold(name, "credentialRefs"):
			if json.Unmarshal(field, &entries) == nil {
				for slot, ref := range entries {
					if validReference(kind, slot, ref) {
						refs[slot] = ref
					}
				}
			}
		case strings.EqualFold(name, "credentialCleanupRefs"):
			if json.Unmarshal(field, &entries) == nil {
				for ref, slot := range entries {
					if validReference(kind, slot, ref) {
						cleanup[ref] = slot
					}
				}
			}
		}
	}
	return refs, cleanup
}

// ReadAvailable is the values of refs still in store, keyed by reference.
// A reference left out without an error is gone from store. An entry that
// could not be read may still exist: it is left out and its error returned,
// so a caller can tell a missing credential from an unreadable one.
// References of another kind or slot are left out.
func ReadAvailable(store Store, kind string, refs map[string]string) (map[string]string, error) {
	values := make(map[string]string, len(refs))
	var failure error
	for _, slot := range slices.Sorted(maps.Keys(refs)) {
		ref := refs[slot]
		if !validReference(kind, slot, ref) {
			continue
		}
		value, ok, err := store.Get(ref)
		if err != nil {
			failure = errors.Join(failure, err)
		} else if ok {
			values[ref] = value
		}
	}
	return values, failure
}

// RestoreValues stores the values read with ReadAvailable again under the
// references refs names, for each entry that is gone. Before the first one
// is stored, write journals them together with pending, so a failure part
// way deletes those stored and keeps the ones it could not delete in the
// journal. On success they are still in the journal: the caller's next
// write takes them out once the configuration names them.
func RestoreValues(store Store, kind string, refs, values, pending map[string]string, write func(map[string]string) error) error {
	journal := maps.Clone(pending)
	if journal == nil {
		journal = make(map[string]string)
	}
	var gone []string
	for _, slot := range slices.Sorted(maps.Keys(refs)) {
		ref := refs[slot]
		if _, kept := values[ref]; !kept {
			continue
		}
		if !validReference(kind, slot, ref) {
			return ErrCorrupt
		}
		if _, ok, err := store.Get(ref); err != nil {
			return err
		} else if ok {
			continue
		}
		gone = append(gone, ref)
		journal[ref] = slot
	}
	if len(gone) == 0 {
		return nil
	}
	if err := write(journal); err != nil {
		return err
	}
	for _, ref := range gone {
		if err := store.Set(ref, values[ref]); err != nil {
			return errors.Join(err, CleanupReferences(store, kind, nil, journal, write))
		}
	}
	return nil
}
