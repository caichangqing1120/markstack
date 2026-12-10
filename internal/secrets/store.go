// Package secrets stores application credentials in the current user's native
// credential vault. It never falls back to a plaintext file.
package secrets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
)

const (
	ModeVault     = "vault"
	ModePrivate   = "private"
	ModeSession   = "session"
	Namespace     = "app.markstack.credentials.v1"
	MaxValueBytes = 128 << 10
)

var (
	ErrUnavailable = errors.New("system credential vault is unavailable or locked")
	ErrDenied      = errors.New("system credential vault access was denied")
	ErrCorrupt     = errors.New("stored credential is invalid or incomplete")
	ErrTooLarge    = errors.New("credential exceeds the supported size")
	ErrMissing     = errors.New("saved credential is not available on this machine")
	ErrCleanup     = errors.New("configuration was saved but an obsolete credential could not be removed")
)

type Store interface {
	Get(key string) (string, bool, error)
	Set(key, value string) error
	Delete(key string) error
}

// New opens only the supplied application namespace. Native connections are
// opened when an operation needs them; constructing a Store reads no secrets.
func New(namespace string) Store { return newNative(namespace) }

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Memory is an explicitly selected, process-local Store for tests and sessions.
// Production code must never select it as an implicit native-vault fallback.
type Memory struct {
	mu     sync.Mutex
	values map[string]string
}

func NewMemory() *Memory { return &Memory{values: make(map[string]string)} }
func (store *Memory) Get(key string) (string, bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	value, ok := store.values[key]
	return value, ok, nil
}
func (store *Memory) Set(key, value string) error {
	if len(value) > MaxValueBytes {
		return ErrTooLarge
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.values == nil {
		store.values = make(map[string]string)
	}
	store.values[key] = value
	return nil
}
func (store *Memory) Delete(key string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	delete(store.values, key)
	return nil
}
