package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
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
		Lines:     strings.Count(string(content), "\n") + 1,
		Reason:    reason,
	}
	dataPath := filepath.Join(bucket, id+".snap")
	if err := os.WriteFile(dataPath, content, 0600); err != nil {
		return SnapshotEntry{}, err
	}
	metaPath := filepath.Join(bucket, id+".json")
	metaBytes, err := json.Marshal(entry)
	if err != nil {
		_ = os.Remove(dataPath)
		return SnapshotEntry{}, err
	}
	if err := os.WriteFile(metaPath, metaBytes, 0600); err != nil {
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

func (s SnapshotStore) bucketDir(filePath string) string {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:16]))
}
