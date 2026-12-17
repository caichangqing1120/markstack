package imagehost

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"unicode/utf8"

	"markstack/internal/secrets"
)

const maxConfigBytes = 32 << 10
const maxStoredConfigBytes = 1 << 20

var (
	ErrUnsafeStore  = errors.New("image host configuration path or permissions are unsafe")
	ErrCorruptStore = errors.New("image host configuration is invalid or too large")
	ErrReadStore    = errors.New("could not read the private image host configuration")
	ErrWriteStore   = errors.New("could not write the private image host configuration")
)

type ConfigStore struct {
	Path    string
	Secrets secrets.Store
}

func DefaultStore() (ConfigStore, error) {
	if path := os.Getenv("MARKSTACK_IMAGEHOST_PATH"); path != "" {
		return ConfigStore{Path: path}, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return ConfigStore{}, ErrReadStore
	}
	return ConfigStore{Path: filepath.Join(base, "MarkStack", "imagehost.json")}, nil
}

func (store ConfigStore) loadRaw() (Config, bool, error) {
	root, name, err := store.openRoot(false)
	if err != nil || root == nil {
		return DefaultConfig(), false, err
	}
	defer root.Close()
	if _, err := root.Lstat(name); errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), false, nil
	}
	cfg, err := readConfig(root, name)
	return cfg, true, err
}

func (store ConfigStore) saveBytes(data []byte) error {
	if len(data) > maxStoredConfigBytes || !utf8.Valid(data) {
		return ErrCorruptStore
	}
	root, name, err := store.openRoot(true)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := readConfig(root, name); err != nil {
		return err
	}
	return replaceBytes(root, name, data)
}

// replaceBytes replaces the private file with data through a temporary file.
func replaceBytes(root *os.Root, name string, data []byte) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ErrWriteStore
	}
	temporary := ".imagehost-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ErrWriteStore
	}
	defer root.Remove(temporary)
	writeErr := writePrivateConfig(file, data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return ErrWriteStore
	}
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() || !privateMode(info.Mode()) {
			return ErrUnsafeStore
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ErrWriteStore
	}
	if err := root.Rename(temporary, name); err != nil {
		return ErrWriteStore
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := root.Open(".")
	if err != nil {
		return ErrWriteStore
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return ErrWriteStore
	}
	return nil
}

func writePrivateConfig(file *os.File, data []byte) error {
	if err := file.Chmod(0600); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}

func (store ConfigStore) openRoot(create bool) (*os.Root, string, error) {
	if store.Path == "" {
		return nil, "", ErrUnsafeStore
	}
	absolute, err := filepath.Abs(store.Path)
	if err != nil {
		return nil, "", ErrUnsafeStore
	}
	directory, name := filepath.Dir(absolute), filepath.Base(absolute)
	if directory == absolute || !filepath.IsLocal(name) {
		return nil, "", ErrUnsafeStore
	}
	if create {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return nil, "", ErrWriteStore
		}
	}
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) && !create {
		return nil, name, nil
	}
	if err != nil {
		return nil, "", ErrReadStore
	}
	if !info.IsDir() || !privateMode(info.Mode()) {
		return nil, "", ErrUnsafeStore
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, "", ErrUnsafeStore
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) || !privateMode(opened.Mode()) {
		root.Close()
		return nil, "", ErrUnsafeStore
	}
	return root, name, nil
}

func readConfig(root *os.Root, name string) (Config, error) {
	fallback := DefaultConfig()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	}
	if err != nil {
		return fallback, ErrReadStore
	}
	if !info.Mode().IsRegular() || !privateMode(info.Mode()) {
		return fallback, ErrUnsafeStore
	}
	if info.Size() > maxStoredConfigBytes {
		return fallback, ErrCorruptStore
	}
	file, err := root.Open(name)
	if err != nil {
		return fallback, ErrReadStore
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !privateMode(opened.Mode()) {
		return fallback, ErrUnsafeStore
	}
	data, err := io.ReadAll(io.LimitReader(file, maxStoredConfigBytes+1))
	if err != nil {
		return fallback, ErrReadStore
	}
	if len(data) > maxStoredConfigBytes || !utf8.Valid(data) || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return fallback, ErrCorruptStore
	}
	return decodeConfig(data)
}

func decodeConfig(data []byte) (Config, error) {
	fallback := DefaultConfig()
	cfg := fallback
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil || decoder.Decode(new(any)) != io.EOF || cfg.validateStored() != nil {
		return fallback, ErrCorruptStore
	}
	sizeCheck := cfg
	sizeCheck.CredentialRefs = nil
	sizeCheck.CredentialCleanupRefs = nil
	if raw, err := json.MarshalIndent(configJSON(sizeCheck), "", "  "); err != nil || len(raw) > maxConfigBytes {
		return fallback, ErrCorruptStore
	}
	return cfg.normalized(), nil
}

func privateMode(mode os.FileMode) bool {
	return runtime.GOOS == "windows" || mode.Perm()&0077 == 0
}
