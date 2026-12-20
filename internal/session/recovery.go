package session

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

const (
	recoveryVersion  = 2
	maxRecoveryBytes = 128 << 20
	maxRecoveryDraft = 128
	maxDraftBytes    = workspace.MaxDocumentSize
)

var (
	ErrCorruptRecovery    = errors.New("invalid recovery journal")
	ErrUnsafeRecoveryPath = errors.New("unsafe recovery journal path")
)

type RecoveryDraft struct {
	ID                int                    `json:"id"`
	Path              string                 `json:"path,omitempty"`
	Title             string                 `json:"title"`
	Body              string                 `json:"body"`
	Saved             string                 `json:"saved"`
	BOM               bool                   `json:"bom,omitempty"`
	Newline           string                 `json:"newline"`
	SavedNewline      string                 `json:"savedNewline,omitempty"`
	DiskExists        bool                   `json:"diskExists,omitempty"`
	DiskSHA256        [sha256.Size]byte      `json:"diskSha256"`
	DiskLocation      string                 `json:"diskLocation,omitempty"`
	Encoding          workspace.TextEncoding `json:"encoding,omitempty"`
	EncodingExplicit  bool                   `json:"encodingExplicit,omitempty"`
	Source            *workspace.SourceState `json:"source,omitempty"`
	SourceUnavailable bool                   `json:"sourceUnavailable,omitempty"`
}

type RecoverySnapshot struct {
	Version  int             `json:"version"`
	Root     string          `json:"root,omitempty"`
	ActiveID int             `json:"activeId,omitempty"`
	Drafts   []RecoveryDraft `json:"drafts"`
}

const maxVerifiedRecoveryEntries = 16

type verifiedRecoveryFile struct {
	info   os.FileInfo
	size   int64
	mod    time.Time
	digest [sha256.Size]byte
}

type verifiedRecoveryEntry struct {
	path string
	file verifiedRecoveryFile
}

var verifiedRecoveryCache struct {
	mu      sync.Mutex
	entries []verifiedRecoveryEntry
}

var recoveryJSONDecodeCount atomic.Int64

func lookupVerifiedRecovery(canonicalPath string) (verifiedRecoveryFile, bool) {
	if canonicalPath == "" {
		return verifiedRecoveryFile{}, false
	}
	verifiedRecoveryCache.mu.Lock()
	defer verifiedRecoveryCache.mu.Unlock()
	for _, entry := range verifiedRecoveryCache.entries {
		if entry.path == canonicalPath {
			return entry.file, true
		}
	}
	return verifiedRecoveryFile{}, false
}

func rememberVerifiedRecovery(canonicalPath string, file verifiedRecoveryFile) {
	if canonicalPath == "" || file.info == nil {
		return
	}
	verifiedRecoveryCache.mu.Lock()
	defer verifiedRecoveryCache.mu.Unlock()
	for i, entry := range verifiedRecoveryCache.entries {
		if entry.path == canonicalPath {
			copy(verifiedRecoveryCache.entries[i:], verifiedRecoveryCache.entries[i+1:])
			verifiedRecoveryCache.entries[len(verifiedRecoveryCache.entries)-1] = verifiedRecoveryEntry{path: canonicalPath, file: file}
			return
		}
	}
	if len(verifiedRecoveryCache.entries) >= maxVerifiedRecoveryEntries {
		copy(verifiedRecoveryCache.entries, verifiedRecoveryCache.entries[1:])
		verifiedRecoveryCache.entries[len(verifiedRecoveryCache.entries)-1] = verifiedRecoveryEntry{path: canonicalPath, file: file}
		return
	}
	verifiedRecoveryCache.entries = append(verifiedRecoveryCache.entries, verifiedRecoveryEntry{path: canonicalPath, file: file})
}

func forgetVerifiedRecovery(canonicalPath string) {
	if canonicalPath == "" {
		return
	}
	verifiedRecoveryCache.mu.Lock()
	defer verifiedRecoveryCache.mu.Unlock()
	for i, entry := range verifiedRecoveryCache.entries {
		if entry.path == canonicalPath {
			copy(verifiedRecoveryCache.entries[i:], verifiedRecoveryCache.entries[i+1:])
			verifiedRecoveryCache.entries[len(verifiedRecoveryCache.entries)-1] = verifiedRecoveryEntry{}
			verifiedRecoveryCache.entries = verifiedRecoveryCache.entries[:len(verifiedRecoveryCache.entries)-1]
			return
		}
	}
}

type RecoveryStore struct{ Path string }

func (store RecoveryStore) Load() (RecoverySnapshot, error) {
	root, name, canonicalPath, err := store.openRootWithKey(false)
	if err != nil || root == nil {
		return RecoverySnapshot{Version: recoveryVersion}, err
	}
	defer root.Close()
	snapshot, exists, verified, err := readRecoveryWithDigest(root, name)
	if err != nil || !exists {
		forgetVerifiedRecovery(canonicalPath)
		return snapshot, err
	}
	if verified.info != nil {
		rememberVerifiedRecovery(canonicalPath, verified)
	}
	return snapshot, nil
}

func (store RecoveryStore) Save(snapshot RecoverySnapshot) error {
	if snapshot.Version == 0 {
		snapshot.Version = recoveryVersion
	}
	if err := validateRecovery(snapshot); err != nil {
		return err
	}
	root, name, canonicalPath, err := store.openRootWithKey(len(snapshot.Drafts) > 0)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	if err := verifyExistingRecovery(root, name, canonicalPath); err != nil {
		return err
	}
	if len(snapshot.Drafts) == 0 {
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		forgetVerifiedRecovery(canonicalPath)
		return syncRecoveryDirectory(root)
	}
	encodingBytes := recoveryEncodingWireBytes(snapshot.Drafts)
	if encodingBytes > maxRecoveryBytes || recoveryTextExceedsWireLimit(snapshot.Drafts, maxRecoveryBytes-encodingBytes) {
		return fmt.Errorf("%w: journal exceeds size limit", ErrCorruptRecovery)
	}
	var journal bytes.Buffer
	encoder := json.NewEncoder(&journal)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrCorruptRecovery, err)
	}
	data := bytes.TrimSuffix(journal.Bytes(), []byte("\n"))
	if len(data) > maxRecoveryBytes {
		return fmt.Errorf("%w: journal exceeds size limit", ErrCorruptRecovery)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temporary := ".recovery-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			forgetVerifiedRecovery(canonicalPath)
			return ErrUnsafeRecoveryPath
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := root.Rename(temporary, name); err != nil {
		return err
	}
	if err := syncRecoveryDirectory(root); err != nil {
		forgetVerifiedRecovery(canonicalPath)
		return err
	}
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() && privateSessionMode(info.Mode()) && info.Size() == int64(len(data)) {
		rememberVerifiedRecovery(canonicalPath, verifiedRecoveryFile{
			info:   info,
			size:   info.Size(),
			mod:    info.ModTime(),
			digest: sha256.Sum256(data),
		})
	} else {
		forgetVerifiedRecovery(canonicalPath)
	}
	return nil
}

func verifyExistingRecovery(root *os.Root, name, canonicalPath string) error {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		forgetVerifiedRecovery(canonicalPath)
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) {
		forgetVerifiedRecovery(canonicalPath)
		return ErrUnsafeRecoveryPath
	}
	if cached, ok := lookupVerifiedRecovery(canonicalPath); ok &&
		os.SameFile(cached.info, info) &&
		info.Size() == cached.size &&
		info.ModTime().Equal(cached.mod) {
		if verified, unsafeErr := verifyCachedRecoveryDigest(root, name, cached); unsafeErr != nil {
			forgetVerifiedRecovery(canonicalPath)
			return unsafeErr
		} else if verified {
			return nil
		}
		forgetVerifiedRecovery(canonicalPath)
	}
	_, exists, verified, err := readRecoveryWithDigest(root, name)
	if err != nil {
		forgetVerifiedRecovery(canonicalPath)
		return err
	}
	if exists && verified.info != nil {
		rememberVerifiedRecovery(canonicalPath, verified)
	} else if !exists {
		forgetVerifiedRecovery(canonicalPath)
	}
	return nil
}

func verifyCachedRecoveryDigest(root *os.Root, name string, cached verifiedRecoveryFile) (bool, error) {
	file, err := root.Open(name)
	if err != nil {
		return false, nil
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil {
		return false, nil
	}
	curInfo, err := root.Lstat(name)
	if err != nil {
		return false, nil
	}
	if !curInfo.Mode().IsRegular() || !privateSessionMode(curInfo.Mode()) {
		return false, ErrUnsafeRecoveryPath
	}
	if !openedInfo.Mode().IsRegular() ||
		!os.SameFile(cached.info, openedInfo) ||
		!os.SameFile(openedInfo, curInfo) ||
		openedInfo.Size() != cached.size ||
		!openedInfo.ModTime().Equal(cached.mod) {
		return false, nil
	}
	h := sha256.New()
	var buf [32 * 1024]byte
	written, err := io.CopyBuffer(h, io.LimitReader(file, maxRecoveryBytes+1), buf[:])
	if err != nil || written != cached.size {
		return false, nil
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return sum == cached.digest, nil
}

func recoveryTextExceedsWireLimit(drafts []RecoveryDraft, limit int) bool {
	remaining := limit
	for _, draft := range drafts {
		remaining -= len(draft.Body) + len(draft.Saved)
	}
	if remaining < 0 {
		return true
	}
	if limit-remaining <= limit/6 {
		return false
	}
	if limit-remaining <= limit/2 && !recoveryTextHasLongEscapes(drafts) {
		return false
	}
	for _, draft := range drafts {
		for _, value := range [...]string{draft.Body, draft.Saved} {
			for _, symbol := range value {
				switch symbol {
				case '"', '\\', '\b', '\f', '\n', '\r', '\t':
					remaining--
				case '\u2028', '\u2029':
					remaining -= 3
				default:
					if symbol < ' ' {
						remaining -= 5
					}
				}
				if remaining < 0 {
					return true
				}
			}
		}
	}
	return false
}
func recoveryEncodingWireBytes(drafts []RecoveryDraft) int {
	total := 0
	for _, draft := range drafts {
		if draft.Source != nil {
			total += base64.StdEncoding.EncodedLen(len(draft.Source.Raw)) + 96*len(draft.Source.Spans) + 64
			for _, raw := range draft.Source.Origins {
				total += base64.StdEncoding.EncodedLen(len(raw)) + 4
			}
		}
	}
	return total
}

func recoveryTextHasLongEscapes(drafts []RecoveryDraft) bool {
	const controls = "\x00\x01\x02\x03\x04\x05\x06\x07\x0b\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f"
	for _, draft := range drafts {
		if strings.ContainsAny(draft.Body, controls) || strings.ContainsAny(draft.Saved, controls) {
			return true
		}
	}
	return false
}

func (store RecoveryStore) openRoot(create bool) (*os.Root, string, error) {
	root, name, _, err := store.openRootWithKey(create)
	return root, name, err
}

func (store RecoveryStore) openRootWithKey(create bool) (*os.Root, string, string, error) {
	if store.Path == "" {
		return nil, "", "", ErrUnsafeRecoveryPath
	}
	absolute, err := filepath.Abs(store.Path)
	if err != nil {
		return nil, "", "", err
	}
	directory, name := filepath.Dir(absolute), filepath.Base(absolute)
	if name == "." || name == string(filepath.Separator) {
		return nil, "", "", ErrUnsafeRecoveryPath
	}
	if create {
		if err := os.MkdirAll(directory, 0700); err != nil {
			return nil, "", "", err
		}
	}
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) && !create {
		return nil, name, "", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	if !info.IsDir() || !privateSessionMode(info.Mode()) {
		return nil, "", "", ErrUnsafeRecoveryPath
	}
	canonicalDir := directory
	if resolved, resolveErr := filepath.EvalSymlinks(directory); resolveErr == nil {
		canonicalDir = filepath.Clean(resolved)
	}
	root, err := os.OpenRoot(directory)
	return root, name, filepath.Join(canonicalDir, name), err
}

func readRecovery(root *os.Root, name string) (RecoverySnapshot, bool, error) {
	snapshot, exists, _, err := readRecoveryWithDigest(root, name)
	return snapshot, exists, err
}

func readRecoveryWithDigest(root *os.Root, name string) (RecoverySnapshot, bool, verifiedRecoveryFile, error) {
	empty := RecoverySnapshot{Version: recoveryVersion}
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return empty, false, verifiedRecoveryFile{}, nil
	}
	if err != nil {
		return empty, false, verifiedRecoveryFile{}, err
	}
	if !info.Mode().IsRegular() || !privateSessionMode(info.Mode()) {
		return empty, false, verifiedRecoveryFile{}, ErrUnsafeRecoveryPath
	}
	if info.Size() > maxRecoveryBytes {
		return empty, false, verifiedRecoveryFile{}, ErrCorruptRecovery
	}
	file, err := root.Open(name)
	if err != nil {
		return empty, false, verifiedRecoveryFile{}, err
	}
	defer file.Close()
	if current, err := root.Lstat(name); err != nil || !current.Mode().IsRegular() {
		return empty, false, verifiedRecoveryFile{}, ErrUnsafeRecoveryPath
	}
	openedInfo, openedStatErr := file.Stat()
	data, err := readRecoveryBytes(file, info.Size())
	if err != nil {
		return empty, false, verifiedRecoveryFile{}, err
	}
	if len(data) > maxRecoveryBytes || !utf8.Valid(data) {
		return empty, false, verifiedRecoveryFile{}, ErrCorruptRecovery
	}
	recoveryJSONDecodeCount.Add(1)
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var snapshot RecoverySnapshot
	if err := decoder.Decode(&snapshot); err != nil || decoder.Decode(new(any)) != io.EOF {
		return empty, false, verifiedRecoveryFile{}, ErrCorruptRecovery
	}
	if err := validateRecovery(snapshot); err != nil {
		return empty, false, verifiedRecoveryFile{}, err
	}
	var verified verifiedRecoveryFile
	if openedStatErr == nil && openedInfo.Mode().IsRegular() && os.SameFile(info, openedInfo) && openedInfo.Size() == int64(len(data)) {
		verified = verifiedRecoveryFile{
			info:   openedInfo,
			size:   openedInfo.Size(),
			mod:    openedInfo.ModTime(),
			digest: sha256.Sum256(data),
		}
	}
	return snapshot, true, verified, nil
}

func readRecoveryBytes(file io.Reader, size int64) ([]byte, error) {
	const limit = maxRecoveryBytes + 1
	journal := make([]byte, 0, min(int(size)+bytes.MinRead, limit))
	var extra [1]byte
	for len(journal) < limit {
		space := journal[len(journal):cap(journal)]
		if len(space) == 0 {
			space = extra[:]
		}
		count, err := file.Read(space)
		if err != nil && err != io.EOF {
			return nil, err
		}
		if len(journal)+count > cap(journal) {
			grown := make([]byte, len(journal), min(2*cap(journal), limit))
			copy(grown, journal)
			journal = append(grown, extra[0])
		} else {
			journal = journal[:len(journal)+count]
		}
		if err == io.EOF {
			break
		}
	}
	return journal, nil
}

func validateRecovery(snapshot RecoverySnapshot) error {
	if (snapshot.Version != 1 && snapshot.Version != recoveryVersion) || len(snapshot.Drafts) > maxRecoveryDraft || snapshot.Root != "" && !filepath.IsAbs(snapshot.Root) {
		return ErrCorruptRecovery
	}
	seen := make(map[int]bool, len(snapshot.Drafts))
	seenPaths := make(map[string]bool, len(snapshot.Drafts))
	active := snapshot.ActiveID == 0
	total := 0
	for _, draft := range snapshot.Drafts {
		total += len(draft.Body) + len(draft.Saved)
		if draft.Source != nil {
			total += len(draft.Source.Raw)
			for _, raw := range draft.Source.Origins {
				total += len(raw)
			}
		}
		if !validRecoveryDraft(draft) || seen[draft.ID] || total > maxRecoveryBytes {
			return ErrCorruptRecovery
		}
		seen[draft.ID] = true
		if draft.Path != "" {
			if seenPaths[draft.DiskLocation] {
				return ErrCorruptRecovery
			}
			seenPaths[draft.DiskLocation] = true
		}
		active = active || snapshot.ActiveID == draft.ID
	}
	if !active {
		return ErrCorruptRecovery
	}
	return nil
}

func validRecoveryDraft(draft RecoveryDraft) bool {
	if draft.ID <= 0 || draft.Title == "" || len(draft.Body) > maxDraftBytes || len(draft.Saved) > maxDraftBytes || !utf8.ValidString(draft.Body) || !utf8.ValidString(draft.Saved) || strings.IndexByte(draft.Body, 0) >= 0 || strings.IndexByte(draft.Saved, 0) >= 0 {
		return false
	}
	if !draft.Encoding.Valid() {
		return false
	}
	if draft.Source != nil {
		if len(draft.Source.Raw) > workspace.MaxDocumentSize || len(draft.Source.Spans) > len(draft.Body)+1 || len(draft.Source.Origins) > len(draft.Source.Spans) {
			return false
		}
		for _, raw := range draft.Source.Origins {
			if len(raw) > workspace.MaxDocumentSize {
				return false
			}
		}
	}
	rawOnlyChange := false
	if draft.Encoding != workspace.EncodingUTF8 && !draft.SourceUnavailable {
		if draft.Source == nil {
			return false
		}
		provenance, err := workspace.RestoreSourceMapWithBOMPolicy(*draft.Source, draft.Body, draft.Encoding, draft.BOM)
		if err != nil {
			return false
		}
		if draft.Body == draft.Saved {
			raw, err := provenance.Encode(draft.Body)
			rawOnlyChange = err == nil && draft.DiskExists && sha256.Sum256(raw) != draft.DiskSHA256
		}
	}
	if draft.Body == draft.Saved && !rawOnlyChange {
		return false
	}
	if draft.Newline != "\n" && draft.Newline != "\r\n" {
		return false
	}
	if draft.SavedNewline != "" && draft.SavedNewline != "\n" && draft.SavedNewline != "\r\n" {
		return false
	}
	if draft.Path == "" {
		return !draft.DiskExists && draft.DiskLocation == ""
	}
	return filepath.IsAbs(draft.Path) && draft.DiskExists && filepath.IsAbs(draft.DiskLocation)
}

func syncRecoveryDirectory(root *os.Root) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func (session *Session) RecoverySnapshot() RecoverySnapshot {
	snapshot := RecoverySnapshot{Version: recoveryVersion, Root: session.Root}
	for _, document := range session.Tabs {
		if !document.Dirty() {
			continue
		}
		draft := RecoveryDraft{
			ID: document.ID, Path: document.Path, Title: document.Title,
			Body: document.Editor.CommittedString(), Saved: document.saved, BOM: document.snapshot.BOM, Newline: document.Newline(), SavedNewline: document.savedNewline(),
		}
		draft.Encoding, draft.EncodingExplicit = document.Encoding(), document.EncodingExplicit()
		if draft.Encoding != workspace.EncodingUTF8 {
			if document.SyncEncoding() == nil && document.encoding.source != nil && document.encoding.committed == draft.Body {
				source := document.encoding.source.State()
				draft.Source = &source
			} else {
				draft.SourceUnavailable = true
			}
		}
		if document.Path != "" {
			if document.recoveryConflict {
				draft.DiskExists, draft.DiskSHA256, draft.DiskLocation = document.recoveryExists, document.recoveryBaseline, document.recoveryLocation
			} else if document.snapshot.Exists() {
				draft.DiskExists, draft.DiskSHA256, draft.DiskLocation = true, document.SnapshotSHA256(), document.snapshot.Location()
			}
		}
		snapshot.Drafts = append(snapshot.Drafts, draft)
		if session.Current() == document {
			snapshot.ActiveID = document.ID
		}
	}
	if snapshot.ActiveID == 0 && len(snapshot.Drafts) > 0 {
		snapshot.ActiveID = snapshot.Drafts[0].ID
	}
	return snapshot
}

func (session *Session) RestoreRecovery(snapshot RecoverySnapshot) error {
	return session.RestoreRecoveryWithOptions(snapshot, RestoreManifestOptions{})
}

func (session *Session) RestoreRecoveryWithOptions(snapshot RecoverySnapshot, opts RestoreManifestOptions) error {
	if err := validateRecovery(snapshot); err != nil {
		return err
	}
	if len(snapshot.Drafts) == 0 {
		return nil
	}
	tabs := make([]*Document, 0, len(snapshot.Drafts))
	active, nextID := 0, 0
	for index, draft := range snapshot.Drafts {
		savedNewline := draft.SavedNewline
		if savedNewline == "" {
			savedNewline = draft.Newline
		}
		editor := text.NewEditor(draft.Body)
		editor.MoveTo(0, false)
		kind := workspace.KindOf(draft.Path)
		if draft.Path == "" {
			kind = workspace.KindOf(draft.Title)
			if kind == workspace.UnsupportedKind {
				kind = workspace.MarkdownKind
			}
		} else if kind == workspace.UnsupportedKind {
			return ErrCorruptRecovery
		}
		document := &Document{
			ID: draft.ID, Path: draft.Path, Title: draft.Title, Kind: kind, Editor: editor, saved: draft.Saved,
			snapshot:       workspace.Snapshot{Path: draft.Path, BOM: draft.BOM, Newline: savedNewline, Encoding: draft.Encoding, EncodingExplicit: draft.EncodingExplicit},
			recoveryExists: draft.DiskExists, recoveryBaseline: draft.DiskSHA256, recoveryLocation: draft.DiskLocation,
		}
		document.initViewHistory()
		if draft.Path != "" {
			location, locationErr := workspace.CanonicalLocation(draft.Path)
			if locationErr == nil && draft.DiskExists && location == draft.DiskLocation {
				var (
					current workspace.Snapshot
					err     error
				)
				if draft.Encoding != workspace.EncodingUTF8 || draft.EncodingExplicit {
					current, err = workspace.LoadAs(draft.Path, draft.Encoding)
					current.EncodingExplicit = draft.EncodingExplicit
				} else {
					current, err = workspace.Load(draft.Path)
				}
				if err == nil && sha256.Sum256(current.Bytes) == draft.DiskSHA256 && current.Location() == draft.DiskLocation {
					// Bytes alone cannot distinguish a BOM from an inserted U+FEFF.
					if (draft.Encoding == workspace.EncodingUTF8 || draft.Encoding == workspace.EncodingUTF16LE || draft.Encoding == workspace.EncodingUTF16BE) && !draft.BOM && current.BOM && "\ufeff"+current.Text == draft.Saved {
						current.Text, current.BOM = draft.Saved, false
					}
					if current.Text != draft.Saved || current.BOM != draft.BOM {
						return ErrCorruptRecovery
					}
					if current.Newline != savedNewline {
						if strings.ContainsAny(current.Text, "\r\n") {
							return ErrCorruptRecovery
						}
						// Line-free baseline bytes cannot reveal the newline; keep the saved preference.
						current.Newline = savedNewline
					}
					document.snapshot = current
					document.snapshotSHA256Done = false
				} else {
					document.recoveryConflict = true
				}
			} else {
				document.recoveryConflict = true
			}
		}
		if draft.Encoding != workspace.EncodingUTF8 {
			if draft.SourceUnavailable {
				document.encoding = encodingJournal{editor: document.Editor, err: workspace.ErrSourceProvenance}
			} else {
				provenance, err := workspace.RestoreSourceMapWithBOMPolicy(*draft.Source, draft.Body, draft.Encoding, draft.BOM)
				if err != nil {
					return ErrCorruptRecovery
				}
				document.initializeEncoding(provenance)
			}
		}
		document.markDirtyBaseline()
		if draft.SavedNewline != "" && draft.Newline != savedNewline {
			document.initLineEndingHistory(draft.Newline)
		}
		tabs = append(tabs, document)
		if draft.ID == snapshot.ActiveID {
			active = index
		}
		nextID = max(nextID, draft.ID)
	}
	var nodes []workspace.Node
	root := snapshot.Root
	if root != "" {
		if info, err := os.Lstat(root); err == nil && info.Mode().IsDir() {
			if !opts.DeferWorkspaceScan {
				nodes, err = workspace.Scan(root)
				if err != nil {
					root = ""
				}
			}
		} else {
			root = ""
		}
	}
	session.Root, session.Nodes = root, nodes
	session.Tabs, session.Active, session.nextID = tabs, active, nextID
	session.pending = nil
	return nil
}
