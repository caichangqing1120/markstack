package syncbackup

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

const (
	EnvConfigPath   = "MARKSTACK_SYNC_CONFIG_PATH"
	maxConfigBytes  = 64 << 10
	ProviderNone    = ""
	ProviderWebDAV  = "webdav"
	ProviderS3      = "s3"
	ProviderGit     = "git"
	BackupExtension = ".msbackup"
)

var ErrCorruptConfig = errors.New("sync configuration is corrupt")

// Config persists non-secret sync & backup settings.
type Config struct {
	Version          int    `json:"version"`
	Provider         string `json:"provider,omitempty"`
	AutoSync         bool   `json:"autoSync,omitempty"`
	SyncPreferences  bool   `json:"syncPreferences"`
	SyncAIConfig     bool   `json:"syncAIConfig"`
	SyncWorkspace    bool   `json:"syncWorkspace"`
	SyncMediaAndRich bool   `json:"syncMediaAndRich,omitempty"`

	WebDAVEndpoint string `json:"webdavEndpoint,omitempty"`
	WebDAVUsername string `json:"webdavUsername,omitempty"`
	WebDAVPath     string `json:"webdavPath,omitempty"`

	S3Endpoint  string `json:"s3Endpoint,omitempty"`
	S3Region    string `json:"s3Region,omitempty"`
	S3Bucket    string `json:"s3Bucket,omitempty"`
	S3Prefix    string `json:"s3Prefix,omitempty"`
	S3AccessKey string `json:"s3AccessKey,omitempty"`

	GitRepoURL string `json:"gitRepoUrl,omitempty"`
	GitBranch  string `json:"gitBranch,omitempty"`

	DeviceID       string `json:"deviceId,omitempty"`
	DeviceName     string `json:"deviceName,omitempty"`
	LastSyncAt     string `json:"lastSyncAt,omitempty"`
	LastSyncStatus string `json:"lastSyncStatus,omitempty"`
}

// Secrets stores sync credentials and archive passphrase exclusively in a 0600 private file.
type Secrets struct {
	Passphrase     string `json:"passphrase,omitempty"`
	WebDAVPassword string `json:"webdavPassword,omitempty"`
	S3SecretKey    string `json:"s3SecretKey,omitempty"`
	GitToken       string `json:"gitToken,omitempty"`
}

func DefaultConfig() Config {
	return Config{
		Version:         1,
		SyncPreferences: true,
		SyncAIConfig:    true,
		SyncWorkspace:   true,
		WebDAVPath:      "markstack-backup" + BackupExtension,
		S3Region:        "auto",
		S3Prefix:        "markstack",
		GitBranch:       "main",
	}
}

func (c Config) Valid() bool {
	if c.Version != 1 {
		return false
	}
	switch c.Provider {
	case ProviderNone, ProviderWebDAV, ProviderS3, ProviderGit:
		return true
	default:
		return false
	}
}

type Store struct {
	Path        string
	SecretsPath string
}

func DefaultStore() (Store, error) {
	if override := os.Getenv(EnvConfigPath); override != "" {
		return StoreForPath(override), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	return StoreForPath(filepath.Join(dir, "markstack", "sync.json")), nil
}

func StoreForPath(path string) Store {
	return Store{
		Path:        path,
		SecretsPath: filepath.Join(filepath.Dir(path), "sync-secrets.json"),
	}
}

func (s Store) Directory() (string, error) {
	dir, _, err := privatefile.SplitPath(s.Path)
	return dir, err
}

func (s Store) SecretsFile() string {
	if s.SecretsPath != "" {
		return s.SecretsPath
	}
	return filepath.Join(filepath.Dir(s.Path), "sync-secrets.json")
}

func (s Store) Load() (Config, Secrets, error) {
	cfg := DefaultConfig()
	dir, name, err := privatefile.SplitPath(s.Path)
	if err != nil {
		return cfg, Secrets{}, err
	}
	root, err := privatefile.OpenRoot(dir, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, Secrets{}, nil
		}
		return cfg, Secrets{}, err
	}
	if root != nil {
		defer root.Close()
		raw, err := privatefile.Read(root, name, maxConfigBytes)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return cfg, Secrets{}, err
		}
		if raw != nil {
			if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
				return cfg, Secrets{}, ErrCorruptConfig
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			loaded := DefaultConfig()
			if err := dec.Decode(&loaded); err != nil || dec.Decode(new(any)) != io.EOF || !loaded.Valid() {
				return cfg, Secrets{}, ErrCorruptConfig
			}
			cfg = loaded
		}
	}

	var secrets Secrets
	secDir, secName, err := privatefile.SplitPath(s.SecretsFile())
	if err != nil {
		return cfg, secrets, err
	}
	secRoot, err := privatefile.OpenRoot(secDir, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, secrets, nil
		}
		return cfg, secrets, err
	}
	if secRoot != nil {
		defer secRoot.Close()
		raw, err := privatefile.Read(secRoot, secName, maxConfigBytes)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return cfg, secrets, err
		}
		if raw != nil {
			if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
				return cfg, secrets, ErrCorruptConfig
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&secrets); err != nil || dec.Decode(new(any)) != io.EOF {
				return cfg, Secrets{}, ErrCorruptConfig
			}
		}
	}
	return cfg, secrets, nil
}

func (s Store) Save(cfg Config, secrets Secrets) error {
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if !cfg.Valid() {
		return ErrCorruptConfig
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir, name, err := privatefile.SplitPath(s.Path)
	if err != nil {
		return err
	}
	root, err := privatefile.OpenRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := privatefile.Replace(root, name, data); err != nil {
		return err
	}

	secData, err := json.MarshalIndent(secrets, "", "  ")
	if err != nil {
		return err
	}
	secData = append(secData, '\n')
	secDir, secName, err := privatefile.SplitPath(s.SecretsFile())
	if err != nil {
		return err
	}
	secRoot, err := privatefile.OpenRoot(secDir, true)
	if err != nil {
		return err
	}
	defer secRoot.Close()
	return privatefile.Replace(secRoot, secName, secData)
}
