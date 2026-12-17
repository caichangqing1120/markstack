package imagehost

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"strings"

	"markstack/internal/secrets"
)

type configJSON Config

func (cfg Config) MarshalJSON() ([]byte, error) {
	return json.Marshal(configJSON(withoutCredentials(cfg)))
}
func withoutCredentials(cfg Config) Config {
	cfg.HTTP.Headers = nil
	cfg.S3.SecretAccessKey = ""
	return cfg
}
func credentialValues(cfg Config) map[string]string {
	values := make(map[string]string)
	if cfg.S3.SecretAccessKey != "" {
		values["s3/secretAccessKey"] = cfg.S3.SecretAccessKey
	}
	for name, value := range cfg.HTTP.Headers {
		values["http/header/"+base64.RawURLEncoding.EncodeToString([]byte(name))] = value
	}
	return values
}
func (cfg Config) validateStored() error {
	// A portable/session config may deliberately have no saved credentials. The
	// upload boundary still uses Validate and reports missing S3 credentials.
	if cfg.S3.SecretAccessKey == "" {
		cfg.S3.SecretAccessKey = "credential-not-saved"
	}
	return cfg.Validate()
}
func applyCredentialValues(cfg Config, values map[string]string) (Config, error) {
	cfg.HTTP.Headers = maps.Clone(cfg.HTTP.Headers)
	for slot, value := range values {
		if slot == "s3/secretAccessKey" {
			cfg.S3.SecretAccessKey = value
			continue
		}
		name, ok := strings.CutPrefix(slot, "http/header/")
		if !ok {
			return cfg, ErrCorruptStore
		}
		decoded, err := base64.RawURLEncoding.DecodeString(name)
		if err != nil || len(decoded) == 0 {
			return cfg, ErrCorruptStore
		}
		if cfg.HTTP.Headers == nil {
			cfg.HTTP.Headers = make(map[string]string)
		}
		cfg.HTTP.Headers[string(decoded)] = value
	}
	if cfg.validateStored() != nil {
		return cfg, ErrCorruptStore
	}
	return cfg, nil
}
func (store ConfigStore) credentialStore() secrets.Store {
	if store.Secrets != nil {
		return store.Secrets
	}
	return secrets.New(secrets.Namespace)
}
func (store ConfigStore) resolveCredentials(cfg Config) (Config, error) {
	values, err := secrets.ReadReferences(store.credentialStore(), "imagehost", cfg.CredentialRefs)
	resolved, applyErr := applyCredentialValues(cfg, values)
	if err != nil {
		return resolved, err
	}
	return resolved, applyErr
}
func (store ConfigStore) Load() (Config, error) {
	cfg, exists, err := store.loadRaw()
	if err != nil || !exists {
		return cfg, err
	}
	switch cfg.CredentialMode {
	case secrets.ModePrivate:
		return cfg, nil
	case secrets.ModeSession:
		clean := withoutCredentials(cfg)
		if len(credentialValues(cfg)) != 0 {
			if err := store.saveCredentialConfig(clean); err != nil {
				return clean, err
			}
		}
		return clean, nil
	}
	if len(credentialValues(cfg)) != 0 {
		if err := store.Save(cfg); err != nil {
			return cfg, err
		}
		return store.Load()
	}
	if len(cfg.CredentialRefs) != 0 {
		return store.resolveCredentials(cfg)
	}
	return cfg, nil
}
func (store ConfigStore) Save(cfg Config) error {
	cfg = cfg.normalized()
	if err := cfg.validateStored(); err != nil {
		return err
	}
	sizeCheck := cfg
	sizeCheck.CredentialRefs = nil
	sizeCheck.CredentialCleanupRefs = nil
	if raw, err := json.MarshalIndent(configJSON(sizeCheck), "", "  "); err != nil || len(raw) > maxConfigBytes {
		return ErrCorruptStore
	}
	previous, _, err := store.loadRaw()
	if err != nil {
		return err
	}
	cfg.CredentialCleanupRefs = maps.Clone(previous.CredentialCleanupRefs)
	if cfg.CredentialMode == secrets.ModePrivate || cfg.CredentialMode == secrets.ModeSession {
		cfg.CredentialRefs = nil
		if cfg.CredentialMode == secrets.ModeSession {
			cfg = withoutCredentials(cfg)
		}
		return secrets.CleanupReferences(store.credentialStore(), "imagehost", previous.CredentialRefs, cfg.CredentialCleanupRefs, func(pending map[string]string) error {
			cfg.CredentialCleanupRefs = pending
			return store.saveCredentialConfig(cfg)
		})
	}
	values := credentialValues(cfg)
	cfg.CredentialMode = secrets.ModeVault
	cfg = withoutCredentials(cfg)
	return secrets.WriteReferences(store.credentialStore(), "imagehost", values, previous.CredentialRefs, cfg.CredentialCleanupRefs, func(refs, pending map[string]string) error {
		cfg.CredentialRefs, cfg.CredentialCleanupRefs = refs, pending
		return store.saveCredentialConfig(cfg)
	})
}

func (store ConfigStore) saveCredentialConfig(cfg Config) error {
	data, err := json.MarshalIndent(configJSON(cfg), "", "  ")
	if err != nil {
		return ErrCorruptStore
	}
	if err := store.saveBytes(data); err != nil {
		return err
	}
	verified, _, err := store.loadRaw()
	if err != nil {
		return err
	}
	if verified.CredentialMode != cfg.CredentialMode || !maps.Equal(verified.CredentialRefs, cfg.CredentialRefs) || !maps.Equal(verified.CredentialCleanupRefs, cfg.CredentialCleanupRefs) {
		return ErrWriteStore
	}
	return nil
}

type portableCredentials struct {
	Version int               `json:"version"`
	Kind    string            `json:"kind"`
	Config  json.RawMessage   `json:"config"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

func (store ConfigStore) ExportPortable(fallback Config) ([]byte, error) {
	cfg, exists, err := store.loadRaw()
	if err != nil {
		return nil, err
	}
	if !exists {
		cfg = fallback.normalized()
	}
	if cfg.CredentialMode == secrets.ModeSession {
		cfg = withoutCredentials(cfg)
	} else if len(cfg.CredentialRefs) != 0 {
		cfg, err = store.resolveCredentials(cfg)
		if err != nil {
			return nil, err
		}
	}
	values := credentialValues(cfg)
	cfg = withoutCredentials(cfg)
	cfg.CredentialRefs = nil
	cfg.CredentialCleanupRefs = nil
	config, err := json.Marshal(cfg)
	if err != nil {
		return nil, ErrCorruptStore
	}
	return json.Marshal(portableCredentials{Version: 1, Kind: "imagehost", Config: config, Secrets: values})
}
func (store ConfigStore) ImportPortable(raw []byte) (Config, error) {
	cfg, err := PreparePortable(raw)
	if err != nil {
		return cfg, err
	}
	if err := store.Save(cfg); err != nil {
		return cfg, err
	}
	return store.Load()
}

// PreparePortable decodes and checks a portable bundle without saving it,
// so a restore can check every part before it changes any.
func PreparePortable(raw []byte) (Config, error) {
	if len(raw) > 2*maxConfigBytes {
		return DefaultConfig(), ErrCorruptStore
	}
	var marker struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &marker) != nil {
		return DefaultConfig(), ErrCorruptStore
	}
	data := raw
	var values map[string]string
	if marker.Version != 0 {
		var bundle portableCredentials
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&bundle) != nil || decoder.Decode(new(any)) != io.EOF || bundle.Version != 1 || bundle.Kind != "imagehost" || len(bundle.Config) == 0 {
			return DefaultConfig(), ErrCorruptStore
		}
		data, values = bundle.Config, bundle.Secrets
	}
	cfg, err := decodeConfig(data)
	if err != nil {
		return cfg, err
	}
	// A portable settings import must not grant filesystem access on a new
	// machine. Existing assets in the backup use portable workspace references.
	cfg.Local.AuthorizedRoots = nil
	if len(cfg.CredentialRefs) != 0 || len(cfg.CredentialCleanupRefs) != 0 {
		return cfg, secrets.ErrMissing
	}
	if values != nil {
		cfg, err = applyCredentialValues(cfg, values)
		if err != nil {
			return cfg, err
		}
	}
	cfg.CredentialMode = secrets.ModeVault
	cfg.CredentialRefs = nil
	cfg.CredentialCleanupRefs = nil
	return cfg, nil
}

// Snapshot is the stored configuration with its credentials read, or the
// fact that there was none, so a failed restore can put it back.
type Snapshot struct {
	exists bool
	cfg    Config
}

// Snapshot reads the stored configuration for a later RestoreSnapshot. The
// credentials are read now: a restore may delete the vault entries the
// stored references point to.
func (store ConfigStore) Snapshot() (Snapshot, error) {
	_, exists, err := store.loadRaw()
	if err != nil || !exists {
		return Snapshot{}, err
	}
	cfg, err := store.Load()
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{exists: true, cfg: cfg}, nil
}

// RestoreSnapshot writes the snapshot back. Without a stored configuration
// at snapshot time it releases the credentials stored since and removes the
// file.
func (store ConfigStore) RestoreSnapshot(snapshot Snapshot) error {
	if snapshot.exists {
		return store.Save(snapshot.cfg)
	}
	if _, exists, err := store.loadRaw(); err != nil || !exists {
		return err
	}
	if err := store.Save(DefaultConfig()); err != nil && !errors.Is(err, secrets.ErrCleanup) {
		return err
	}
	root, name, err := store.openRoot(false)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrWriteStore
	}
	return nil
}
