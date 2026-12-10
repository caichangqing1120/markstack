package session

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"markstack/internal/workspace"
)

const (
	maxSnapshotsPerFile = 20
	maxSnapshotBytes    = 512 << 10

	SnapshotReasonManual        = "manual"
	SnapshotReasonAutoSave      = "autosave"
	SnapshotReasonBeforeRestore = "before-restore"
)

// SnapshotEntry describes a saved local file revision.
type SnapshotEntry struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	SHA256    string    `json:"sha256"`
	Size      int       `json:"size"`
	Lines     int       `json:"lines"`
	Reason    string    `json:"reason,omitempty"`
}

// SnapshotStore manages deduplicated bounded local file history outside Git.
type SnapshotStore struct {
	Dir string
}

// DefaultSnapshotDir resolves the isolated local history directory.
func DefaultSnapshotDir() string {
	if override := strings.TrimSpace(os.Getenv("MARKSTACK_SNAPSHOTS_DIR")); override != "" {
		return override
	}
	if os.Getenv("VIVA_HEADLESS") == "1" || testing.Testing() {
		return ""
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, "markstack", "snapshots")
}

// Record stores a deduplicated manual snapshot if content is within bounds and differs from the latest.
func (s SnapshotStore) Record(filePath string, content []byte) (SnapshotEntry, error) {
	return s.RecordWithReason(filePath, content, SnapshotReasonManual)
}

// RecordWithReason stores a deduplicated snapshot tagged with its trigger reason.
func (s SnapshotStore) RecordWithReason(filePath string, content []byte, reason string) (SnapshotEntry, error) {
	if s.Dir == "" || filePath == "" || len(content) == 0 || len(content) > maxSnapshotBytes {
		return SnapshotEntry{}, errors.New("snapshot skipped")
	}
	decoded, err := workspace.DecodeText(content)
	if err != nil {
		return SnapshotEntry{}, err
	}
	bucket := s.bucketDir(filePath)
	if err := os.MkdirAll(bucket, 0700); err != nil {
		return SnapshotEntry{}, err
	}
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])

	existing := s.List(filePath)
	if len(existing) > 0 && existing[0].SHA256 == digest {
		return existing[0], nil
	}
	now := time.Now().UTC()
	id := now.Format("20060102T150405.000000000Z") + "-" + digest[:8]
	entry := SnapshotEntry{
		ID:        id,
		Timestamp: now,
		SHA256:    digest,
		Size:      len(content),
		Lines:     strings.Count(decoded.Text, "\n") + 1,
		Reason:    reason,
	}
	dataName := id + ".snap"
	dataPath := filepath.Join(bucket, dataName)
	if err := writeSnapshotFileAtomic(bucket, dataName, content); err != nil {
		return SnapshotEntry{}, err
	}
	metaBytes, err := json.Marshal(entry)
	if err != nil {
		_ = os.Remove(dataPath)
		return SnapshotEntry{}, err
	}
	if err := writeSnapshotFileAtomic(bucket, id+".json", metaBytes); err != nil {
		_ = os.Remove(dataPath)
		return SnapshotEntry{}, err
	}
	updated := append([]SnapshotEntry{entry}, existing...)
	for i := maxSnapshotsPerFile; i < len(updated); i++ {
		_ = os.Remove(filepath.Join(bucket, updated[i].ID+".snap"))
		_ = os.Remove(filepath.Join(bucket, updated[i].ID+".json"))
	}
	return entry, nil
}

// List returns newest-first local snapshots for filePath.
func (s SnapshotStore) List(filePath string) []SnapshotEntry {
	if s.Dir == "" || filePath == "" {
		return nil
	}
	bucket := s.bucketDir(filePath)
	items, err := os.ReadDir(bucket)
	if err != nil {
		return nil
	}
	var out []SnapshotEntry
	for _, it := range items {
		if it.IsDir() || !strings.HasSuffix(it.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(bucket, it.Name()))
		if err != nil {
			continue
		}
		var entry SnapshotEntry
		if err := json.Unmarshal(raw, &entry); err == nil && entry.ID != "" {
			out = append(out, entry)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Timestamp.After(out[j].Timestamp)
	})
	return out
}

// Load reads snapshot bytes for id belonging to filePath.
func (s SnapshotStore) Load(filePath, id string) ([]byte, error) {
	if s.Dir == "" || filePath == "" || id == "" || strings.ContainsAny(id, `/\..`) && strings.Contains(id, "..") {
		return nil, os.ErrNotExist
	}
	clean := filepath.Base(id)
	if clean != id {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(s.bucketDir(filePath), clean+".snap"))
}

// Delete removes one local snapshot and its metadata entry for filePath.
func (s SnapshotStore) Delete(filePath, id string) error {
	if s.Dir == "" || filePath == "" || id == "" || strings.Contains(id, "..") {
		return os.ErrNotExist
	}
	clean := filepath.Base(id)
	if clean != id {
		return os.ErrNotExist
	}
	bucket := s.bucketDir(filePath)
	_ = os.Remove(filepath.Join(bucket, clean+".json"))
	return os.Remove(filepath.Join(bucket, clean+".snap"))
}

// MigrateBucket moves (or merges) local snapshot history when a file is renamed.
func (s SnapshotStore) MigrateBucket(oldPath, newPath string) error {
	if s.Dir == "" || oldPath == "" || newPath == "" {
		return nil
	}
	oldBucket := s.bucketDir(oldPath)
	newBucket := s.bucketDir(newPath)
	if oldBucket == newBucket {
		return nil
	}
	oldInfo, err := os.Stat(oldBucket)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !oldInfo.IsDir() {
		return nil
	}
	if _, err := os.Stat(newBucket); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(oldBucket, newBucket); err != nil {
			return err
		}
		return syncDirectoryPath(s.Dir)
	} else if err != nil {
		return err
	}
	entries, err := os.ReadDir(oldBucket)
	if err != nil {
		return err
	}
	for _, suffix := range []string{".snap", ".json"} {
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, suffix) {
				continue
			}
			src := filepath.Join(oldBucket, name)
			dst := filepath.Join(newBucket, name)
			if _, statErr := os.Stat(dst); errors.Is(statErr, os.ErrNotExist) {
				if err := os.Rename(src, dst); err != nil {
					return err
				}
			} else if statErr == nil {
				_ = os.Remove(src)
			} else {
				return statErr
			}
		}
	}
	_ = os.Remove(oldBucket)
	if err := syncDirectoryPath(newBucket); err != nil {
		return err
	}
	merged := s.List(newPath)
	for i := maxSnapshotsPerFile; i < len(merged); i++ {
		_ = os.Remove(filepath.Join(newBucket, merged[i].ID+".snap"))
		_ = os.Remove(filepath.Join(newBucket, merged[i].ID+".json"))
	}
	return nil
}

func writeSnapshotFileAtomic(dir, name string, data []byte) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmpPath := filepath.Join(dir, ".snap-"+hex.EncodeToString(nonce[:]))
	file, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()
	if runtime.GOOS != "windows" {
		if err := file.Chmod(0600); err != nil {
			_ = file.Close()
			return err
		}
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, name)); err != nil {
		return err
	}
	renamed = true
	return syncDirectoryPath(dir)
}

func syncDirectoryPath(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (s SnapshotStore) bucketDir(filePath string) string {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:16]))
}
