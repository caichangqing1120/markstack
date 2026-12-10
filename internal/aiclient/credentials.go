package aiclient

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"strings"

	"markstack/internal/secrets"
)

// configJSON deliberately has no MarshalJSON method. Only the explicit private
// encoder and the in-memory portable bundle may encode migrated secret fields.
type configJSON Config

func (cfg Config) MarshalJSON() ([]byte, error) {
	return json.Marshal(configJSON(withoutCredentials(cfg)))
}
func withoutCredentials(cfg Config) Config {
	cfg.APIKey = ""
	cfg.CustomHeaders = nil
	cfg.Providers = append([]AIProviderProfile(nil), cfg.Providers...)
	for i := range cfg.Providers {
		cfg.Providers[i].APIKey = ""
		cfg.Providers[i].CustomHeaders = nil
	}
	return cfg
}
func profileSlot(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "profile/" + hex.EncodeToString(sum[:])
}
func mainSlot(cfg Config) string {
	if cfg.ActiveProviderID != "" {
		return profileSlot(cfg.ActiveProviderID)
	}
	return "main"
}
func credentialValues(cfg Config) map[string]string {
	values := make(map[string]string)
	collect := func(prefix string, p AIProviderProfile) {
		if p.APIKey != "" {
			values[prefix+"/apiKey"] = p.APIKey
		}
		for name, value := range p.CustomHeaders {
			values[prefix+"/header/"+base64.RawURLEncoding.EncodeToString([]byte(name))] = value
		}
	}
	collect(mainSlot(cfg), cfg.Profile(""))
	for _, p := range cfg.Providers {
		collect(profileSlot(p.ID), p)
	}
	return values
}
func applyCredentialValues(cfg Config, values map[string]string) (Config, error) {
	remaining := maps.Clone(values)
	apply := func(prefix string, p AIProviderProfile) (AIProviderProfile, error) {
		if value, ok := values[prefix+"/apiKey"]; ok {
			p.APIKey = value
			delete(remaining, prefix+"/apiKey")
		}
		headers := maps.Clone(p.CustomHeaders)
		for slot, value := range values {
			name, ok := strings.CutPrefix(slot, prefix+"/header/")
			if !ok {
				continue
			}
			decoded, err := base64.RawURLEncoding.DecodeString(name)
			if err != nil || len(decoded) == 0 {
				return p, ErrCorruptStore
			}
			if headers == nil {
				headers = make(map[string]string)
			}
			headers[string(decoded)] = value
			delete(remaining, slot)
		}
		p.CustomHeaders = headers
		return p, nil
	}
	var err error
	cfg.Providers = append([]AIProviderProfile(nil), cfg.Providers...)
	for i, p := range cfg.Providers {
		cfg.Providers[i], err = apply(profileSlot(p.ID), p)
		if err != nil {
			return cfg, err
		}
	}
	profile, err := apply(mainSlot(cfg), cfg.Profile(""))
	if err != nil {
		return cfg, err
	}
	cfg = cfg.WithProfile(profile).Normalize()
	if len(remaining) != 0 || cfg.Validate() != nil {
		return cfg, ErrCorruptStore
	}
	return cfg, nil
}
func (store Store) credentialStore() secrets.Store {
	if store.Secrets != nil {
		return store.Secrets
	}
	return secrets.New(secrets.Namespace)
}
func (store Store) resolveCredentials(cfg Config) (Config, error) {
	values, err := secrets.ReadReferences(store.credentialStore(), "ai", cfg.CredentialRefs)
	resolved, applyErr := applyCredentialValues(cfg, values)
	if err != nil {
		return resolved, err
	}
	return resolved, applyErr
}
func (store Store) Load() (Config, error) {
	cfg, exists, err := store.loadRaw()
	if err != nil || !exists {
		return cfg, err
	}
	switch cfg.CredentialMode {
	case secrets.ModePrivate:
		return cfg, nil
	case secrets.ModeSession:
		return withoutCredentials(cfg), nil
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
func (store Store) Save(cfg Config) error {
	if cfg.ServerPort == 0 {
		return ErrCorruptStore
	}
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	sizeCheck := cfg
	sizeCheck.CredentialRefs = nil
	if raw, err := json.MarshalIndent(configJSON(sizeCheck), "", "  "); err != nil || len(raw) > maxConfigBytes {
		return ErrCorruptStore
	}
	previous, _, err := store.loadRaw()
	if err != nil {
		return err
	}
	if cfg.CredentialMode == secrets.ModePrivate {
		cfg.CredentialRefs = nil
		data, err := json.MarshalIndent(configJSON(cfg), "", "  ")
		if err != nil {
			return ErrCorruptStore
		}
		return store.saveBytes(data)
	}
	values := credentialValues(cfg)
	previousRefs := previous.CredentialRefs
	if cfg.CredentialMode == secrets.ModeSession {
		values = nil
		previousRefs = nil
	} else {
		cfg.CredentialMode = secrets.ModeVault
	}
	cfg = withoutCredentials(cfg)
	return secrets.WriteReferences(store.credentialStore(), "ai", values, previousRefs, func(refs map[string]string) error {
		cfg.CredentialRefs = refs
		data, err := json.MarshalIndent(cfg, "", "  ")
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
		if verified.CredentialMode != cfg.CredentialMode || !maps.Equal(verified.CredentialRefs, refs) {
			return ErrWriteStore
		}
		return nil
	})
}

type portableCredentials struct {
	Version int               `json:"version"`
	Kind    string            `json:"kind"`
	Config  json.RawMessage   `json:"config"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

func decodePortable(data []byte, kind string) (portableCredentials, error) {
	var bundle portableCredentials
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&bundle) != nil || decoder.Decode(new(any)) != io.EOF || bundle.Version != 1 || bundle.Kind != kind || len(bundle.Config) == 0 {
		return bundle, ErrCorruptStore
	}
	return bundle, nil
}

// ExportPortable creates bytes only in memory. The caller must place them
// directly in the existing encrypted archive, never in a temporary JSON file.
func (store Store) ExportPortable(fallback Config) ([]byte, error) {
	cfg, exists, err := store.loadRaw()
	if err != nil {
		return nil, err
	}
	if !exists {
		cfg = fallback.Normalize()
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
	config, err := json.Marshal(cfg)
	if err != nil {
		return nil, ErrCorruptStore
	}
	return json.Marshal(portableCredentials{Version: 1, Kind: "ai", Config: config, Secrets: values})
}

// ImportPortable accepts both versioned bundles and legacy inline configs.
// Local refs are never imported; secrets enter the destination vault before the
// config is replaced. A nil error includes a successful save and readback.
func (store Store) ImportPortable(raw []byte) (Config, error) {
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
		bundle, err := decodePortable(raw, "ai")
		if err != nil {
			return DefaultConfig(), err
		}
		data, values = bundle.Config, bundle.Secrets
	}
	cfg, err := decodeConfig(data)
	if err != nil {
		return cfg, err
	}
	if len(cfg.CredentialRefs) != 0 {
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
	if err := store.Save(cfg); err != nil {
		return cfg, err
	}
	return store.Load()
}
