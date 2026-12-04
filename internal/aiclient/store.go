package aiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"markstack/internal/privatefile"
)

const maxConfigBytes = 128 << 10

var (
	ErrUnsafeStore  = errors.New("AI configuration path or permissions are unsafe")
	ErrCorruptStore = errors.New("AI configuration is invalid or too large")
	ErrReadStore    = errors.New("could not read the private AI configuration")
	ErrWriteStore   = errors.New("could not write the private AI configuration")
)

type Store struct{ Path string }

func DefaultPath() (string, error) {
	if path := os.Getenv("MARKSTACK_AI_CONFIG_PATH"); path != "" {
		return path, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", ErrReadStore
	}
	return filepath.Join(base, "MarkStack", "ai.json"), nil
}

func Enabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_AI_CONFIG_PATH") != ""
}

func (store Store) Load() (Config, error) {
	fallback := DefaultConfig()
	directory, name, err := privatefile.SplitPath(store.Path)
	if err != nil {
		return fallback, ErrUnsafeStore
	}
	root, err := privatefile.OpenRoot(directory, false)
	if os.IsNotExist(err) {
		return fallback, nil
	}
	if err != nil {
		return fallback, storeError(err, ErrReadStore)
	}
	defer root.Close()
	data, err := privatefile.Read(root, name, maxConfigBytes)
	if os.IsNotExist(err) {
		return fallback, nil
	}
	if err != nil {
		return fallback, storeError(err, ErrReadStore)
	}
	data = bytes.TrimSpace(data)
	if !utf8.Valid(data) || len(data) == 0 || data[0] != '{' {
		return fallback, ErrCorruptStore
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	cfg := fallback
	if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF || cfg.ServerPort == 0 {
		return fallback, ErrCorruptStore
	}
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return fallback, ErrCorruptStore
	}
	return cfg, nil
}

func (store Store) Save(cfg Config) error {
	if cfg.ServerPort == 0 {
		return errors.New("MCP server port must be between 1024 and 65535")
	}
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil || len(data) > maxConfigBytes {
		return ErrCorruptStore
	}
	directory, name, err := privatefile.SplitPath(store.Path)
	if err != nil {
		return ErrUnsafeStore
	}
	root, err := privatefile.OpenRoot(directory, true)
	if err != nil {
		return storeError(err, ErrWriteStore)
	}
	defer root.Close()
	return storeError(privatefile.Replace(root, name, data), ErrWriteStore)
}

func storeError(err, fallback error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, privatefile.ErrUnsafe):
		return ErrUnsafeStore
	case errors.Is(err, privatefile.ErrTooLarge):
		return ErrCorruptStore
	default:
		return fallback
	}
}
