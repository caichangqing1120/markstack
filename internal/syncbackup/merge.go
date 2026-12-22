package syncbackup

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"markstack/internal/privatefile"
	"markstack/internal/workspace"
)

const (
	embeddedMetaArchivePath = "__markstack_sync/manifest.json"
	maxStateBytes           = 4 << 20
)

type DeviceRecord struct {
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	LastSyncAt string `json:"lastSyncAt"`
}

type SyncState struct {
	Version   int                          `json:"version"`
	Target    string                       `json:"target,omitempty"`
	Baseline  map[string]string            `json:"baseline,omitempty"`
	Devices   []DeviceRecord               `json:"devices,omitempty"`
	Baselines map[string]map[string]string `json:"baselines,omitempty"`
}

type ConflictRecord struct {
	ArchivePath  string `json:"archivePath"`
	WorkspaceRel string `json:"workspaceRel"`
	ConflictRel  string `json:"conflictRel"`
	RemoteDevice string `json:"remoteDevice"`
	DetectedAt   string `json:"detectedAt"`
	LocalBytes   []byte `json:"-"`
	RemoteBytes  []byte `json:"-"`
}

type RemoteTreeMeta struct {
	DeviceID   string            `json:"deviceId,omitempty"`
	DeviceName string            `json:"deviceName,omitempty"`
	UpdatedAt  string            `json:"updatedAt,omitempty"`
	Tombstones map[string]string `json:"tombstones,omitempty"` // archivePath -> RFC3339 deletedAt
	Devices    []DeviceRecord    `json:"devices,omitempty"`
}

type MergeResult struct {
	MergedRemote map[string][]byte
	ToWriteLocal map[string][]byte
	ToDeleteRel  []string // workspace/... relative paths deleted cleanly on remote
	Conflicts    []ConflictRecord
	NextBaseline map[string]string
	Tombstones   map[string]string
	Devices      []DeviceRecord
	NeedPush     bool
	PulledCount  int
	PushedCount  int
}

// EnsureDeviceIdentity populates a persistent DeviceID and human-readable DeviceName on cfg if empty.
func EnsureDeviceIdentity(cfg Config) (Config, bool) {
	changed := false
	if strings.TrimSpace(cfg.DeviceID) == "" {
		var rnd [6]byte
		_, _ = rand.Read(rnd[:])
		cfg.DeviceID = hex.EncodeToString(rnd[:])
		changed = true
	}
	if strings.TrimSpace(cfg.DeviceName) == "" {
		host, err := os.Hostname()
		if err != nil || strings.TrimSpace(host) == "" {
			host = "MarkStack-Desktop"
		}
		cfg.DeviceName = sanitizeDeviceName(host)
		changed = true
	}
	return cfg, changed
}

func sanitizeDeviceName(raw string) string {
	raw = strings.TrimSpace(raw)
	if idx := strings.IndexByte(raw, '.'); idx > 0 {
		raw = raw[:idx]
	}
	var out strings.Builder
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			out.WriteRune(r)
			if out.Len() >= 24 {
				break
			}
		}
	}
	if out.Len() == 0 {
		return "Device"
	}
	return out.String()
}

func (s Store) StateFile() string {
	return filepath.Join(filepath.Dir(s.Path), "sync-state.json")
}

func (s Store) LoadSyncState() SyncState {
	fallback := SyncState{Version: 1, Baseline: make(map[string]string)}
	if s.Path == "" {
		return fallback
	}
	dir, name, err := privatefile.SplitPath(s.StateFile())
	if err != nil {
		return fallback
	}
	root, err := privatefile.OpenRoot(dir, false)
	if err != nil || root == nil {
		return fallback
	}
	defer root.Close()
	raw, err := privatefile.Read(root, name, maxStateBytes)
	if err != nil || len(raw) == 0 {
		return fallback
	}
	var st SyncState
	if json.Unmarshal(raw, &st) != nil {
		return fallback
	}
	if st.Baseline == nil {
		st.Baseline = make(map[string]string)
	}
	return st
}

func (s Store) SaveSyncState(st SyncState) error {
	if s.Path == "" {
		return nil
	}
	st.Version = 1
	dir, name, err := privatefile.SplitPath(s.StateFile())
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil || len(data) > maxStateBytes {
		return errors.New("sync state exceeds size limit")
	}
	root, err := privatefile.OpenRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	return privatefile.Replace(root, name, append(data, '\n'))
}

func ConflictCopyArchivePath(archivePath, remoteDevice string, now time.Time) string {
	dev := sanitizeDeviceName(remoteDevice)
	if dev == "" {
		dev = "remote"
	}
	stamp := now.UTC().Format("20060102-150405")
	ext := path.Ext(archivePath)
	stem := strings.TrimSuffix(archivePath, ext)
	candidate := stem + " (conflict-" + dev + "-" + stamp + ")" + ext
	if !validArchiveName(candidate) {
		return archivePath + ".conflict"
	}
	return candidate
}

func isWorkspaceDocument(archivePath string) bool {
	if !strings.HasPrefix(archivePath, "workspace/") {
		return false
	}
	return workspace.IsMarkdown(archivePath) || workspace.KindOf(archivePath) == workspace.RichHTMLKind
}

func MergeTrees(
	baseline map[string]string,
	local map[string][]byte,
	remote map[string][]byte,
	remoteExists bool,
	remoteMeta RemoteTreeMeta,
	deviceID, deviceName string,
	now time.Time,
) MergeResult {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowStr := now.UTC().Format(time.RFC3339)

	res := MergeResult{
		MergedRemote: make(map[string][]byte),
		ToWriteLocal: make(map[string][]byte),
		NextBaseline: make(map[string]string),
		Tombstones:   make(map[string]string),
	}
	for k, v := range remoteMeta.Tombstones {
		if k != "" && k != embeddedMetaArchivePath {
			res.Tombstones[k] = v
		}
	}

	devices := upsertDeviceRecord(remoteMeta.Devices, DeviceRecord{
		DeviceID:   deviceID,
		DeviceName: deviceName,
		LastSyncAt: nowStr,
	})
	res.Devices = devices

	if !remoteExists {
		// Initial push to empty remote: every local file becomes baseline & remote.
		for p, data := range local {
			if p == embeddedMetaArchivePath {
				continue
			}
			res.MergedRemote[p] = data
			res.NextBaseline[p] = ContentHash(data)
			res.PushedCount++
		}
		res.NeedPush = true
		return res
	}

	allPaths := make(map[string]struct{}, len(baseline)+len(local)+len(remote))
	for p := range baseline {
		if p != embeddedMetaArchivePath {
			allPaths[p] = struct{}{}
		}
	}
	for p := range local {
		if p != embeddedMetaArchivePath {
			allPaths[p] = struct{}{}
		}
	}
	for p := range remote {
		if p != embeddedMetaArchivePath {
			allPaths[p] = struct{}{}
		}
	}

	sortedPaths := make([]string, 0, len(allPaths))
	for p := range allPaths {
		sortedPaths = append(sortedPaths, p)
	}
	sort.Strings(sortedPaths)

	remoteDevLabel := remoteMeta.DeviceName
	if remoteDevLabel == "" {
		remoteDevLabel = "remote"
	}

	for _, p := range sortedPaths {
		baseHash, inBase := baseline[p]
		locBytes, inLocal := local[p]
		remBytes, inRemote := remote[p]
		var locHash, remHash string
		if inLocal {
			locHash = ContentHash(locBytes)
		}
		if inRemote {
			remHash = ContentHash(remBytes)
		}

		switch {
		case inLocal && inRemote && locHash == remHash:
			// Identical on both sides.
			res.MergedRemote[p] = locBytes
			res.NextBaseline[p] = locHash
			delete(res.Tombstones, p)

		case !inLocal && !inRemote:
			// Deleted on both sides.
			delete(res.NextBaseline, p)

		case inBase && inLocal && !inRemote:
			// Remote deleted p.
			if locHash == baseHash {
				// Unchanged locally -> honor remote deletion!
				if rel, ok := strings.CutPrefix(p, "workspace/"); ok && rel != "" {
					res.ToDeleteRel = append(res.ToDeleteRel, rel)
				}
				res.PulledCount++
			} else {
				// Modified locally while deleted remotely -> keep local edit safely and re-push!
				res.MergedRemote[p] = locBytes
				res.NextBaseline[p] = locHash
				delete(res.Tombstones, p)
				res.PushedCount++
				res.NeedPush = true
			}

		case inBase && !inLocal && inRemote:
			// Deleted locally.
			if remHash == baseHash {
				// Unchanged remotely -> propagate local deletion via tombstone!
				res.Tombstones[p] = nowStr
				res.PushedCount++
				res.NeedPush = true
			} else {
				// Modified on remote while deleted locally -> restore remote edit so data isn't lost!
				res.MergedRemote[p] = remBytes
				res.ToWriteLocal[p] = remBytes
				res.NextBaseline[p] = remHash
				res.PulledCount++
			}

		case !inBase && inLocal && !inRemote:
			// Newly created on local (unless tombstoned? No: if not in our baseline and exists locally, push it unless it was never synced).
			res.MergedRemote[p] = locBytes
			res.NextBaseline[p] = locHash
			delete(res.Tombstones, p)
			res.PushedCount++
			res.NeedPush = true

		case !inBase && !inLocal && inRemote:
			// Newly created on remote -> pull cleanly!
			res.MergedRemote[p] = remBytes
			res.ToWriteLocal[p] = remBytes
			res.NextBaseline[p] = remHash
			res.PulledCount++

		case inLocal && inRemote && locHash != remHash:
			if inBase && locHash == baseHash {
				// Only remote changed -> fast-forward pull!
				res.MergedRemote[p] = remBytes
				res.ToWriteLocal[p] = remBytes
				res.NextBaseline[p] = remHash
				res.PulledCount++
			} else if inBase && remHash == baseHash {
				// Only local changed -> fast-forward push!
				res.MergedRemote[p] = locBytes
				res.NextBaseline[p] = locHash
				res.PushedCount++
				res.NeedPush = true
			} else {
				// TRUE CONFLICT: both modified differently (or divergent initial sync)!
				if isWorkspaceDocument(p) && !bytes.Equal(locBytes, remBytes) {
					conflictPath := ConflictCopyArchivePath(p, remoteDevLabel, now)
					wsRel := strings.TrimPrefix(p, "workspace/")
					conflictRel := strings.TrimPrefix(conflictPath, "workspace/")
					res.MergedRemote[p] = locBytes
					res.NextBaseline[p] = locHash
					res.MergedRemote[conflictPath] = remBytes
					res.ToWriteLocal[conflictPath] = remBytes
					res.NextBaseline[conflictPath] = remHash
					res.Conflicts = append(res.Conflicts, ConflictRecord{
						ArchivePath:  p,
						WorkspaceRel: wsRel,
						ConflictRel:  conflictRel,
						RemoteDevice: remoteDevLabel,
						DetectedAt:   nowStr,
						LocalBytes:   bytes.Clone(locBytes),
						RemoteBytes:  bytes.Clone(remBytes),
					})
					res.NeedPush = true
					res.PulledCount++
					res.PushedCount++
				} else {
					// Config/binary asset: keep local version and push cleanly.
					res.MergedRemote[p] = locBytes
					res.NextBaseline[p] = locHash
					res.NeedPush = true
					res.PushedCount++
				}
			}
		}
	}
	return res
}

func upsertDeviceRecord(existing []DeviceRecord, rec DeviceRecord) []DeviceRecord {
	if rec.DeviceID == "" {
		return existing
	}
	out := make([]DeviceRecord, 0, len(existing)+1)
	found := false
	for _, item := range existing {
		if item.DeviceID == rec.DeviceID {
			out = append(out, rec)
			found = true
		} else if item.DeviceID != "" {
			out = append(out, item)
		}
	}
	if !found {
		out = append(out, rec)
	}
	if len(out) > 32 {
		out = out[len(out)-32:]
	}
	return out
}
