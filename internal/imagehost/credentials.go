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
	return store.writeCredentialConfig(cfg, store.saveBytes)
}

// writeCredentialConfig writes cfg with write and checks that the file
// reads back with its mode and references.
func (store ConfigStore) writeCredentialConfig(cfg Config, write func([]byte) error) error {
	data, err := json.MarshalIndent(configJSON(cfg), "", "  ")
	if err != nil {
		return ErrCorruptStore
	}
	if err := write(data); err != nil {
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
// fact that there was none, so a failed restore can put it back. A file
// that could not be loaded keeps its bytes when they could be read, the
// credential references and cleanup journal it still names, and the
// credentials those references still resolve to.
type Snapshot struct {
	exists  bool
	cfg     Config
	raw     []byte
	err     error
	refs    map[string]string
	cleanup map[string]string
	values  map[string]string
	// unread is why a credential the file names could not be read: it may
	// still exist, but its value is not kept.
	unread error
}

// Unreadable reports why the stored configuration could not be loaded, or
// nil.
func (snapshot Snapshot) Unreadable() error { return snapshot.err }

// KeptOnCleanupFailure reports that RestoreSnapshot writes the stored
// configuration back before it releases credentials, so a failed cleanup
// still leaves it in place. A file that was absent or could not be loaded
// is put back only after the cleanup.
func (snapshot Snapshot) KeptOnCleanupFailure() bool {
	return snapshot.exists && snapshot.err == nil
}

// Exact reports that RestoreSnapshot can put the configuration back as it
// was: there was none, it loaded, or its bytes were read, it was corrupt
// or only missed credentials, and every credential it names was read or
// is known to be gone.
func (snapshot Snapshot) Exact() bool {
	return !snapshot.exists || snapshot.err == nil ||
		snapshot.raw != nil && snapshot.unread == nil && (errors.Is(snapshot.err, ErrCorruptStore) || errors.Is(snapshot.err, secrets.ErrMissing))
}

// Snapshot reads the stored configuration for a later RestoreSnapshot. The
// credentials are read now: a restore may delete the vault entries the
// stored references point to. A configuration that cannot be loaded does
// not fail the snapshot: its reason, its bytes when they can be read, the
// references they name and the credentials still in the vault are kept.
func (store ConfigStore) Snapshot() Snapshot {
	_, exists, err := store.loadRaw()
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
	if snapshot.raw != nil {
		snapshot.refs, snapshot.cleanup = secrets.StoredReferences("imagehost", snapshot.raw)
		snapshot.values, snapshot.unread = secrets.ReadAvailable(store.credentialStore(), "imagehost", snapshot.refs)
	}
	return snapshot
}

// PrepareRestore lets a restore replace a configuration the snapshot could
// not load, which Save would refuse to replace. The file is rewritten
// without credential references, and the credentials it named together
// with its cleanup journal are journaled, so the restore's save releases
// them. This happens only while the file still holds the bytes the
// snapshot read; a file changed or removed since is an error, and so is a
// credential the snapshot could not read, which a rollback could not put
// back.
func (store ConfigStore) PrepareRestore(snapshot Snapshot) error {
	if snapshot.unread != nil {
		return snapshot.unread
	}
	if snapshot.raw == nil || !snapshot.Exact() {
		return nil
	}
	current, err := store.readBytes()
	if err != nil {
		return err
	}
	if !bytes.Equal(current, snapshot.raw) {
		return ErrCorruptStore
	}
	base := DefaultConfig()
	if errors.Is(snapshot.err, secrets.ErrMissing) {
		if base, _, err = store.loadRaw(); err != nil {
			return err
		}
	}
	journal := make(map[string]string)
	maps.Copy(journal, snapshot.cleanup)
	for slot, ref := range snapshot.refs {
		if _, ok := snapshot.values[ref]; ok {
			journal[ref] = slot
		}
	}
	base.CredentialRefs, base.CredentialCleanupRefs = nil, journal
	// saveBytes refuses to replace a file that does not load.
	return store.writeCredentialConfig(base, store.writeBytes)
}

// RestoreSnapshot writes the snapshot back and releases the credentials
// stored since. When releasing them fails with secrets.ErrCleanup, the file
// keeps their references in its cleanup journal for a later save to retry,
// and the error is returned. A file the snapshot found absent is removed,
// and the bytes of one it could not load are written back unchanged, only
// after its credentials are back and the others were released.
func (store ConfigStore) RestoreSnapshot(snapshot Snapshot) error {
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
	if !snapshot.exists && current == nil || snapshot.exists && bytes.Equal(current, snapshot.raw) {
		return nil
	}
	if err := store.releaseSince(snapshot); err != nil {
		return err
	}
	if !snapshot.exists {
		return store.remove()
	}
	return store.writeBytes(snapshot.raw)
}

// releaseSince puts the credentials of snapshot back under the references
// it names and releases every other reference the stored file uses or
// journals. The file stops using its references first and journals each
// one until it is deleted. Every write also journals the snapshot's
// credentials: until the snapshot bytes, which name them, are back, a
// failure leaves them for a later save to remove instead of orphaned.
func (store ConfigStore) releaseSince(snapshot Snapshot) error {
	current, _, err := store.loadRaw()
	if err != nil {
		return err
	}
	kept := make(map[string]bool, len(snapshot.refs))
	for _, ref := range snapshot.refs {
		kept[ref] = true
	}
	journal := make(map[string]string)
	for ref, slot := range current.CredentialCleanupRefs {
		if !kept[ref] {
			journal[ref] = slot
		}
	}
	for slot, ref := range current.CredentialRefs {
		if !kept[ref] {
			journal[ref] = slot
		}
	}
	current.CredentialRefs = nil
	write := func(pending map[string]string) error {
		pending = maps.Clone(pending)
		if pending == nil {
			pending = make(map[string]string)
		}
		for slot, ref := range snapshot.refs {
			if _, ok := snapshot.values[ref]; ok {
				pending[ref] = slot
			}
		}
		current.CredentialCleanupRefs = pending
		return store.saveCredentialConfig(current)
	}
	vault := store.credentialStore()
	if err := secrets.RestoreValues(vault, "imagehost", snapshot.refs, snapshot.values, journal, write); err != nil {
		return err
	}
	return secrets.CleanupReferences(vault, "imagehost", nil, journal, write)
}

// readBytes is the stored file, or nil when there is none.
func (store ConfigStore) readBytes() ([]byte, error) {
	root, name, err := store.openRoot(false)
	if err != nil || root == nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrReadStore
	}
	if !info.Mode().IsRegular() || !privateMode(info.Mode()) {
		return nil, ErrUnsafeStore
	}
	if info.Size() > maxStoredConfigBytes {
		return nil, ErrCorruptStore
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, ErrReadStore
	}
	return data, nil
}

// writeBytes writes data back as the stored file whatever it holds; only a
// restore uses it, for bytes read from that file.
func (store ConfigStore) writeBytes(data []byte) error {
	root, name, err := store.openRoot(true)
	if err != nil {
		return err
	}
	defer root.Close()
	return replaceBytes(root, name, data)
}

func (store ConfigStore) remove() error {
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
