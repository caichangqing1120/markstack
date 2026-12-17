package aiclient

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"strings"

	"markstack/internal/privatefile"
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
	cfg.CLIEnv = nil
	cfg.Providers = append([]AIProviderProfile(nil), cfg.Providers...)
	for i := range cfg.Providers {
		cfg.Providers[i].APIKey = ""
		cfg.Providers[i].CustomHeaders = nil
		cfg.Providers[i].CLIEnv = nil
	}
	cfg.MCPServers = append([]MCPServerConfig(nil), cfg.MCPServers...)
	for i := range cfg.MCPServers {
		cfg.MCPServers[i].BearerToken = ""
		cfg.MCPServers[i].Headers = nil
		cfg.MCPServers[i].Env = nil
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
	collectMap := func(prefix string, entries map[string]string) {
		for name, value := range entries {
			values[prefix+base64.RawURLEncoding.EncodeToString([]byte(name))] = value
		}
	}
	collect := func(prefix string, p AIProviderProfile) {
		if p.APIKey != "" {
			values[prefix+"/apiKey"] = p.APIKey
		}
		collectMap(prefix+"/header/", p.CustomHeaders)
		collectMap(prefix+"/cliEnv/", p.CLIEnv)
	}
	collect(mainSlot(cfg), cfg.Profile(""))
	for _, p := range cfg.Providers {
		collect(profileSlot(p.ID), p)
	}
	for _, server := range cfg.MCPServers {
		prefix := "mcp/" + profileSlot(server.ID)
		if server.BearerToken != "" {
			values[prefix+"/bearerToken"] = server.BearerToken
		}
		collectMap(prefix+"/header/", server.Headers)
		collectMap(prefix+"/env/", server.Env)
	}
	return values
}
func applyCredentialValues(cfg Config, values map[string]string) (Config, error) {
	remaining := maps.Clone(values)
	applyMap := func(prefix string, entries map[string]string) (map[string]string, error) {
		entries = maps.Clone(entries)
		for slot, value := range values {
			name, ok := strings.CutPrefix(slot, prefix)
			if !ok {
				continue
			}
			decoded, err := base64.RawURLEncoding.DecodeString(name)
			if err != nil || len(decoded) == 0 {
				return nil, ErrCorruptStore
			}
			if entries == nil {
				entries = make(map[string]string)
			}
			entries[string(decoded)] = value
			delete(remaining, slot)
		}
		return entries, nil
	}
	apply := func(prefix string, p AIProviderProfile) (AIProviderProfile, error) {
		if value, ok := values[prefix+"/apiKey"]; ok {
			p.APIKey = value
			delete(remaining, prefix+"/apiKey")
		}
		var err error
		p.CustomHeaders, err = applyMap(prefix+"/header/", p.CustomHeaders)
		if err != nil {
			return p, err
		}
		p.CLIEnv, err = applyMap(prefix+"/cliEnv/", p.CLIEnv)
		return p, err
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
	cfg.MCPServers = append([]MCPServerConfig(nil), cfg.MCPServers...)
	for i := range cfg.MCPServers {
		server := &cfg.MCPServers[i]
		prefix := "mcp/" + profileSlot(server.ID)
		if value, ok := values[prefix+"/bearerToken"]; ok {
			server.BearerToken = value
			delete(remaining, prefix+"/bearerToken")
		}
		server.Headers, err = applyMap(prefix+"/header/", server.Headers)
		if err != nil {
			return cfg, err
		}
		server.Env, err = applyMap(prefix+"/env/", server.Env)
		if err != nil {
			return cfg, err
		}
	}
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
		return secrets.CleanupReferences(store.credentialStore(), "ai", previous.CredentialRefs, cfg.CredentialCleanupRefs, func(pending map[string]string) error {
			cfg.CredentialCleanupRefs = pending
			return store.saveCredentialConfig(cfg)
		})
	}
	values := credentialValues(cfg)
	cfg.CredentialMode = secrets.ModeVault
	cfg = withoutCredentials(cfg)
	return secrets.WriteReferences(store.credentialStore(), "ai", values, previous.CredentialRefs, cfg.CredentialCleanupRefs, func(refs, pending map[string]string) error {
		cfg.CredentialRefs, cfg.CredentialCleanupRefs = refs, pending
		return store.saveCredentialConfig(cfg)
	})
}

func (store Store) saveCredentialConfig(cfg Config) error {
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
	cfg.CredentialCleanupRefs = nil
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
// fact that there was none, so a failed restore can put it back. A file
// that could not be loaded keeps its bytes when they could be read, and the
// credentials its references still name.
type Snapshot struct {
	exists bool
	cfg    Config
	raw    []byte
	values map[string]string
	err    error
}

// Unreadable reports why the stored configuration could not be loaded, or
// nil.
func (snapshot Snapshot) Unreadable() error { return snapshot.err }

// KeptOnCleanupFailure reports that RestoreSnapshot writes the stored
// configuration back before it releases credentials, so a failed cleanup
// still leaves it in place. A file that was absent or corrupt is put back
// only after the cleanup.
func (snapshot Snapshot) KeptOnCleanupFailure() bool {
	return snapshot.exists && (snapshot.err == nil || snapshot.raw != nil && errors.Is(snapshot.err, secrets.ErrMissing))
}

// Exact reports that RestoreSnapshot can put the configuration back as it
// was: there was none, it loaded, or its bytes were read and it was corrupt
// or only missed credentials.
func (snapshot Snapshot) Exact() bool {
	return !snapshot.exists || snapshot.err == nil ||
		snapshot.raw != nil && (errors.Is(snapshot.err, ErrCorruptStore) || errors.Is(snapshot.err, secrets.ErrMissing))
}

// Snapshot reads the stored configuration for a later RestoreSnapshot. The
// credentials are read now: a restore may delete the vault entries the
// stored references point to. A configuration that cannot be loaded does
// not fail the snapshot: its reason, its bytes when they can be read and
// the credentials still in the vault are kept.
func (store Store) Snapshot() Snapshot {
	stored, exists, err := store.loadRaw()
	if err == nil && !exists {
		return Snapshot{}
	}
	if err == nil {
		var cfg Config
		if cfg, err = store.Load(); err == nil {
			return Snapshot{exists: true, cfg: cfg}
		}
	}
	snapshot := Snapshot{exists: true, err: err}
	snapshot.raw, _ = store.readBytes()
	if errors.Is(err, secrets.ErrMissing) {
		snapshot.values = secrets.ReadAvailable(store.credentialStore(), "ai", stored.CredentialRefs)
	}
	return snapshot
}

// PrepareRestore lets a restore replace a configuration the snapshot could
// not load, which Save would refuse to replace: a corrupt file is removed,
// and references to missing credentials are dropped. Either happens only
// while the file still holds the bytes the snapshot read.
func (store Store) PrepareRestore(snapshot Snapshot) error {
	if snapshot.raw == nil || !snapshot.Exact() {
		return nil
	}
	current, err := store.readBytes()
	if err != nil || current == nil {
		return err
	}
	if !bytes.Equal(current, snapshot.raw) {
		return ErrCorruptStore
	}
	if errors.Is(snapshot.err, ErrCorruptStore) {
		return store.remove()
	}
	cfg, _, err := store.loadRaw()
	if err != nil {
		return err
	}
	cfg.CredentialRefs = maps.Clone(cfg.CredentialRefs)
	for slot, ref := range cfg.CredentialRefs {
		if _, ok := snapshot.values[ref]; !ok {
			delete(cfg.CredentialRefs, slot)
		}
	}
	return store.saveCredentialConfig(cfg)
}

// RestoreSnapshot writes the snapshot back and releases the credentials
// stored since. When releasing them fails with secrets.ErrCleanup, the file
// keeps their references in its cleanup journal for a later save to retry,
// and the error is returned. A file the snapshot found absent is removed,
// and the bytes of one it could not load are written back, only after the
// credentials were released.
func (store Store) RestoreSnapshot(snapshot Snapshot) error {
	if snapshot.exists && snapshot.err == nil {
		return store.Save(snapshot.cfg)
	}
	if snapshot.exists && snapshot.raw == nil {
		// Bytes that could not be read could not be replaced either.
		return nil
	}
	current, err := store.readBytes()
	if err != nil {
		return err
	}
	if current == nil {
		if snapshot.exists {
			return store.saveBytes(snapshot.raw)
		}
		return nil
	}
	if snapshot.exists && bytes.Equal(current, snapshot.raw) {
		return nil
	}
	if stored, err := decodeConfig(snapshot.raw); snapshot.exists && err == nil {
		// Credentials were missing: put back the ones that were there and
		// the references as they were.
		return store.releaseSince(stored, snapshot.values)
	}
	if err := store.releaseSince(DefaultConfig(), nil); err != nil {
		return err
	}
	if !snapshot.exists {
		return store.remove()
	}
	return store.saveBytes(snapshot.raw)
}

// releaseSince writes target with its credential references, puts the
// credentials in values back under their references, and releases every
// reference the stored file has that target does not use, journaling them
// in the file until they are deleted.
func (store Store) releaseSince(target Config, values map[string]string) error {
	current, _, err := store.loadRaw()
	if err != nil {
		return err
	}
	vault := store.credentialStore()
	if err := secrets.WriteAvailable(vault, values); err != nil {
		return err
	}
	obsolete := make(map[string]string)
	for slot, ref := range current.CredentialRefs {
		if target.CredentialRefs[slot] != ref {
			obsolete[slot] = ref
		}
	}
	pending := maps.Clone(target.CredentialCleanupRefs)
	if pending == nil {
		pending = make(map[string]string)
	}
	maps.Copy(pending, current.CredentialCleanupRefs)
	for _, ref := range target.CredentialRefs {
		delete(pending, ref)
	}
	return secrets.CleanupReferences(vault, "ai", obsolete, pending, func(journal map[string]string) error {
		target.CredentialCleanupRefs = journal
		return store.saveCredentialConfig(target)
	})
}

// readBytes is the stored file, or nil when there is none.
func (store Store) readBytes() ([]byte, error) {
	directory, name, err := privatefile.SplitPath(store.Path)
	if err != nil {
		return nil, ErrUnsafeStore
	}
	root, err := privatefile.OpenRoot(directory, false)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, storeError(err, ErrReadStore)
	}
	defer root.Close()
	data, err := privatefile.Read(root, name, maxStoredConfigBytes)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, storeError(err, ErrReadStore)
}

func (store Store) remove() error {
	directory, name, err := privatefile.SplitPath(store.Path)
	if err != nil {
		return ErrUnsafeStore
	}
	root, err := privatefile.OpenRoot(directory, false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return storeError(err, ErrWriteStore)
	}
	defer root.Close()
	if err := root.Remove(name); err != nil && !os.IsNotExist(err) {
		return ErrWriteStore
	}
	return nil
}
