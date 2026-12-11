package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// Windows limits one CREDENTIAL blob to 2560 bytes. Immutable data records and
// an atomically replaced manifest preserve already valid larger header values.
// Values at or below the native limit occupy exactly one data record.
const nativeBlobBytes = 2560

type chunkManifest struct {
	Version  int    `json:"v"`
	Revision string `json:"revision"`
	Size     int    `json:"size"`
	Count    int    `json:"count"`
	Hash     string `json:"hash"`
}

type chunkStore struct {
	raw Store
	mu  sync.Mutex
}

func (store *chunkStore) manifest(key string) (chunkManifest, bool, error) {
	raw, ok, err := store.raw.Get(key)
	if err != nil || !ok {
		return chunkManifest{}, ok, err
	}
	var m chunkManifest
	if json.Unmarshal([]byte(raw), &m) != nil || m.Version != 1 || len(m.Revision) != 32 || m.Size < 0 || m.Size > MaxValueBytes || m.Count != max(1, (m.Size+nativeBlobBytes-1)/nativeBlobBytes) || len(m.Hash) != 64 {
		return m, true, ErrCorrupt
	}
	if _, err := hex.DecodeString(m.Revision); err != nil {
		return m, true, ErrCorrupt
	}
	return m, true, nil
}
func chunkKey(key string, m chunkManifest, index int) string {
	return fmt.Sprintf("%s/%s/%d", key, m.Revision, index)
}
func (store *chunkStore) Get(key string) (string, bool, error) {
	for range 3 {
		m, ok, err := store.manifest(key)
		if err != nil || !ok {
			return "", ok, err
		}
		data := make([]byte, 0, m.Size)
		complete := true
		for i := range m.Count {
			part, present, err := store.raw.Get(chunkKey(key, m, i))
			if err != nil {
				return "", false, err
			}
			if !present || len(part) > nativeBlobBytes || len(data)+len(part) > m.Size {
				complete = false
				break
			}
			data = append(data, part...)
		}
		if complete && len(data) == m.Size && digest(string(data)) == m.Hash {
			return string(data), true, nil
		}
		// A concurrent writer may have replaced the manifest and removed its
		// predecessor's chunks after this read began. Retry the new generation.
		current, present, err := store.manifest(key)
		if err != nil {
			return "", false, err
		}
		if !present {
			return "", false, nil
		}
		if current.Revision == m.Revision {
			return "", false, ErrCorrupt
		}
	}
	return "", false, ErrCorrupt
}
func (store *chunkStore) Set(key, value string) error {
	if len(value) > MaxValueBytes {
		return ErrTooLarge
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	old, exists, err := store.manifest(key)
	if err != nil && !errors.Is(err, ErrCorrupt) {
		return err
	}
	if err != nil {
		exists = false
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return ErrUnavailable
	}
	m := chunkManifest{Version: 1, Revision: hex.EncodeToString(nonce[:]), Size: len(value), Count: max(1, (len(value)+nativeBlobBytes-1)/nativeBlobBytes), Hash: digest(value)}
	committed := false
	defer func() {
		if !committed {
			store.removeChunks(key, m)
		}
	}()
	for i := range m.Count {
		part := value[min(i*nativeBlobBytes, len(value)):min((i+1)*nativeBlobBytes, len(value))]
		name := chunkKey(key, m, i)
		if err := store.raw.Set(name, part); err != nil {
			return err
		}
		if got, ok, err := store.raw.Get(name); err != nil {
			return err
		} else if !ok || got != part {
			return ErrCorrupt
		}
	}
	raw, _ := json.Marshal(m)
	if err := store.raw.Set(key, string(raw)); err != nil {
		return err
	}
	// After the manifest write, keep both generations if verification fails:
	// the caller can retry Get regardless of which atomic write became visible.
	committed = true
	if got, ok, err := store.raw.Get(key); err != nil {
		return err
	} else if !ok || got != string(raw) {
		return ErrCorrupt
	}
	if exists {
		store.removeChunks(key, old)
	}
	return nil
}
func (store *chunkStore) removeChunks(key string, m chunkManifest) {
	for i := range m.Count {
		_ = store.raw.Delete(chunkKey(key, m, i))
	}
}
func (store *chunkStore) Delete(key string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	m, exists, err := store.manifest(key)
	if err != nil && !errors.Is(err, ErrCorrupt) {
		return err
	}
	if err != nil {
		m = chunkManifest{}
	}
	if !exists {
		return nil
	}
	var failure error
	for i := range m.Count {
		if err := store.raw.Delete(chunkKey(key, m, i)); err != nil {
			failure = errors.Join(failure, err)
		}
	}
	// Keep the manifest until every chunk has gone so a failed delete can retry.
	if failure != nil {
		return failure
	}
	return store.raw.Delete(key)
}
