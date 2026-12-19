package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	ErrConflict         = errors.New("document changed on disk")
	ErrDocumentTooLarge = fmt.Errorf("document exceeds the %d MiB size limit", MaxDocumentSize>>20)
	ErrReadOnlyPreview  = errors.New("oversized document preview cannot be saved")
	ErrReadOnlyEncoding = errors.New("document encoding is unsupported or malformed")
)

const LargePreviewSize = 64 << 10

var utf8BOM = []byte{0xef, 0xbb, 0xbf}

type Snapshot struct {
	Path             string
	Bytes            []byte
	Text             string
	BOM              bool
	Newline          string
	Mode             os.FileMode
	Preview          bool
	Encoding         TextEncoding
	EncodingExplicit bool
	decoded          DecodedText

	exists      bool
	fingerprint [sha256.Size]byte
	info        os.FileInfo
	location    string
}

func (snapshot Snapshot) Exists() bool     { return snapshot.exists }
func (snapshot Snapshot) Location() string { return snapshot.location }
func (snapshot Snapshot) Size() int64 {
	if snapshot.info == nil {
		return 0
	}
	return snapshot.info.Size()
}

type DiskRevision struct {
	location string
	info     os.FileInfo
	state    uint8
}

func (snapshot Snapshot) Revision() DiskRevision {
	if !snapshot.exists {
		return DiskRevision{}
	}
	return DiskRevision{location: snapshot.location, info: snapshot.info, state: 1}
}

func ReadDiskRevision(path string) DiskRevision {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return DiskRevision{state: 2}
	}
	if err != nil || !info.Mode().IsRegular() {
		return DiskRevision{state: 3}
	}
	location, err := CanonicalLocation(path)
	if err != nil {
		return DiskRevision{state: 3}
	}
	return DiskRevision{location: location, info: info, state: 1}
}

func (revision DiskRevision) Available() bool { return revision.state == 1 }

func (revision DiskRevision) Same(other DiskRevision) bool {
	return revision.state == other.state && revision.location == other.location &&
		(!revision.Available() || revision.SameFile(other))
}

func (revision DiskRevision) SameFile(other DiskRevision) bool {
	return revision.Available() && other.Available() && SameFileRevision(revision.info, other.info)
}

func SameFileRevision(left, right os.FileInfo) bool {
	return left != nil && right != nil && os.SameFile(left, right) && left.Size() == right.Size() &&
		left.Mode() == right.Mode() && left.ModTime().Equal(right.ModTime())
}

func (snapshot Snapshot) SameRevision(other Snapshot) bool {
	return !snapshot.Preview && !other.Preview && snapshot.exists && other.exists && snapshot.location == other.location &&
		os.SameFile(snapshot.info, other.info) && snapshot.fingerprint == other.fingerprint
}

func Load(path string) (Snapshot, error) {
	return load(path, false)
}

func LoadView(path string) (Snapshot, error) {
	return load(path, KindOf(path) != RichHTMLKind && KindOf(path) != UnsupportedKind)
}
func LoadAs(path string, encoding TextEncoding) (Snapshot, error) {
	return loadEncoded(path, false, &encoding, true)
}
func LoadViewAs(path string, encoding TextEncoding) (Snapshot, error) {
	return loadEncoded(path, KindOf(path) != RichHTMLKind && KindOf(path) != UnsupportedKind, &encoding, true)
}

func load(path string, allowPreview bool) (Snapshot, error) {
	return loadEncoded(path, allowPreview, nil, false)
}
func loadEncoded(path string, allowPreview bool, forced *TextEncoding, explicit bool) (Snapshot, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return Snapshot{}, err
	}
	location, err := CanonicalLocation(path)
	if err != nil {
		return Snapshot{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Snapshot{}, err
	}
	if !info.Mode().IsRegular() {
		return Snapshot{}, fmt.Errorf("not a supported text file: %s", path)
	}
	if !allowPreview && info.Size() > MaxDocumentSize {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrDocumentTooLarge, path)
	}
	file, err := os.Open(path)
	if err != nil {
		return Snapshot{}, err
	}
	defer file.Close()
	return loadOpenedEncoded(file, info, path, location, allowPreview, forced, explicit)
}

func LoadWorkspaceMarkdown(directory, relative string) (Snapshot, error) {
	return loadWorkspaceMarkdown(directory, relative, false)
}

func LoadWorkspaceMarkdownView(directory, relative string) (Snapshot, error) {
	return loadWorkspaceMarkdown(directory, relative, true)
}

func loadWorkspaceMarkdown(directory, relative string, allowPreview bool) (Snapshot, error) {
	if !IsMarkdown(relative) {
		return Snapshot{}, ErrOutsideWorkspace
	}
	return loadWorkspaceDocument(directory, relative, allowPreview)
}

// LoadWorkspaceDocument reads a supported document through the workspace root.
func LoadWorkspaceDocument(directory, relative string) (Snapshot, error) {
	return loadWorkspaceDocument(directory, relative, false)
}

func loadWorkspaceDocument(directory, relative string, allowPreview bool) (Snapshot, error) {
	if !filepath.IsLocal(relative) || filepath.Clean(relative) != relative || KindOf(relative) == UnsupportedKind {
		return Snapshot{}, ErrOutsideWorkspace
	}
	location := filepath.Join(directory, relative)
	rootInfo, err := os.Lstat(directory)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return Snapshot{}, ErrOutsideWorkspace
	}
	canonical, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return Snapshot{}, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Snapshot{}, err
	}
	defer root.Close()
	openedRoot, err := root.Stat(".")
	if err != nil || !os.SameFile(rootInfo, openedRoot) {
		return Snapshot{}, ErrOutsideWorkspace
	}
	for ancestor := filepath.Dir(relative); ancestor != "."; ancestor = filepath.Dir(ancestor) {
		info, err := root.Lstat(ancestor)
		if err != nil {
			return Snapshot{}, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return Snapshot{}, ErrOutsideWorkspace
		}
	}
	info, err := root.Lstat(relative)
	if err != nil {
		return Snapshot{}, err
	}
	if !info.Mode().IsRegular() {
		return Snapshot{}, ErrOutsideWorkspace
	}
	if !allowPreview && info.Size() > MaxDocumentSize {
		return Snapshot{}, ErrDocumentTooLarge
	}
	file, err := root.Open(relative)
	if err != nil {
		return Snapshot{}, err
	}
	defer file.Close()
	return loadOpened(file, info, location, filepath.Join(canonical, relative), allowPreview)
}

func loadOpened(file *os.File, expected os.FileInfo, path, location string, allowPreview bool) (Snapshot, error) {
	return loadOpenedEncoded(file, expected, path, location, allowPreview, nil, false)
}
func loadOpenedEncoded(file *os.File, expected os.FileInfo, path, location string, allowPreview bool, forced *TextEncoding, explicit bool) (Snapshot, error) {
	opened, err := file.Stat()
	if err != nil || !SameFileRevision(expected, opened) {
		return Snapshot{}, ErrConflict
	}
	overLimit := expected.Size() > MaxDocumentSize
	limit := int64(MaxDocumentSize + 1)
	if overLimit && allowPreview {
		limit = LargePreviewSize
	}
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return Snapshot{}, err
	}
	current, err := file.Stat()
	if err != nil || !SameFileRevision(expected, current) || int64(len(data)) != min(expected.Size(), limit) {
		return Snapshot{}, ErrConflict
	}
	if overLimit && allowPreview {
		data, err = previewEncodedPrefix(data, forced)
		if err != nil {
			return Snapshot{}, err
		}
	}
	snapshot, err := decodeSnapshotAs(path, location, expected, data, forced, explicit)
	if errors.Is(err, ErrDocumentTooLarge) && allowPreview {
		data, err = previewEncodedPrefix(data[:min(len(data), LargePreviewSize)], forced)
		if err != nil {
			return Snapshot{}, err
		}
		snapshot, err = decodeSnapshotAs(path, location, expected, data, forced, explicit)
		overLimit = true
	}
	if err == nil && overLimit {
		snapshot.Preview = true
	}
	return snapshot, err
}

func decodeSnapshot(path, location string, info os.FileInfo, data []byte) (Snapshot, error) {
	return decodeSnapshotAs(path, location, info, data, nil, false)
}
func decodeSnapshotAs(path, location string, info os.FileInfo, data []byte, forced *TextEncoding, explicit bool) (Snapshot, error) {
	if len(data) > MaxDocumentSize {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrDocumentTooLarge, path)
	}
	var decoded DecodedText
	var err error
	if forced != nil {
		decoded, err = DecodeTextAs(data, *forced)
	} else {
		decoded, err = DecodeText(data)
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: %s", err, path)
	}
	newline := "\n"
	if strings.Contains(decoded.Text, "\r\n") {
		newline = "\r\n"
	}
	return Snapshot{
		Path: path, Bytes: data, Text: decoded.Text, BOM: decoded.BOM, Newline: newline, Encoding: decoded.Encoding, EncodingExplicit: explicit, decoded: decoded,
		Mode: info.Mode().Perm(), exists: true, fingerprint: sha256.Sum256(data), info: info, location: location,
	}, nil
}

func (snapshot Snapshot) Encode(text string) ([]byte, error) {
	if snapshot.Encoding == EncodingUTF8 {
		return EncodeText(text, EncodingUTF8, snapshot.BOM)
	}
	if text == snapshot.Text {
		return append([]byte(nil), snapshot.Bytes...), nil
	}
	return nil, ErrSourceProvenance
}

func Write(snapshot Snapshot, next []byte) (Snapshot, error) {
	if snapshot.Preview {
		return Snapshot{}, ErrReadOnlyPreview
	}
	if snapshot.Path == "" || KindOf(snapshot.Path) == UnsupportedKind {
		return Snapshot{}, fmt.Errorf("choose a supported document path: %s", snapshot.Path)
	}
	if len(next) > MaxDocumentSize {
		return Snapshot{}, ErrDocumentTooLarge
	}
	if _, err := DecodeTextAs(next, snapshot.Encoding); err != nil {
		return Snapshot{}, err
	}
	if snapshot.exists {
		if err := Verify(snapshot); err != nil {
			return Snapshot{}, err
		}
	} else if _, err := os.Lstat(snapshot.Path); err == nil {
		return Snapshot{}, ErrConflict
	} else if !errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, err
	}
	if snapshot.exists && bytes.Equal(snapshot.Bytes, next) {
		return snapshot, nil
	}
	mode := snapshot.Mode
	if mode == 0 {
		mode = 0644
	}
	var writeErr error
	if snapshot.exists {
		writeErr = writeAtomic(snapshot.Path, next, mode)
	} else {
		writeErr = writeAtomicNew(snapshot.Path, next, mode)
	}
	if writeErr != nil {
		return Snapshot{}, writeErr
	}
	return loadEncoded(snapshot.Path, false, &snapshot.Encoding, snapshot.EncodingExplicit)
}

func Verify(snapshot Snapshot) error {
	if snapshot.Path == "" || !snapshot.exists {
		return ErrConflict
	}
	location, err := CanonicalLocation(snapshot.Path)
	if err != nil || location != snapshot.location {
		return ErrConflict
	}
	info, err := os.Lstat(snapshot.Path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, snapshot.info) {
		return ErrConflict
	}
	if snapshot.Preview {
		if !SameFileRevision(info, snapshot.info) {
			return ErrConflict
		}
		return nil
	}
	if info.Size() != int64(len(snapshot.Bytes)) {
		return ErrConflict
	}
	file, err := os.Open(snapshot.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !SameFileRevision(info, opened) {
		return ErrConflict
	}
	current, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
	if err != nil {
		return err
	}
	if sha256.Sum256(current) != snapshot.fingerprint {
		return ErrConflict
	}
	return nil
}

func stageAtomic(path string, data []byte, mode os.FileMode) (string, error) {
	temp, err := os.CreateTemp(filepath.Dir(path), ".markstack-*")
	if err != nil {
		return "", err
	}
	name := temp.Name()
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		os.Remove(name)
		return "", err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		os.Remove(name)
		return "", err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		os.Remove(name)
		return "", err
	}
	if err := temp.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}

// ExportWriteState classifies the durability boundary of an atomic export write.
type ExportWriteState uint8

const (
	// ExportUncommitted indicates the target file was not replaced (failed or
	// canceled before os.Rename, or os.Rename itself failed).
	ExportUncommitted ExportWriteState = iota
	// ExportCommitted indicates os.Rename and parent directory sync both succeeded.
	ExportCommitted
	// ExportCommittedDirSyncFailed indicates os.Rename already committed the
	// target file on disk, but syncing the parent directory subsequently failed.
	ExportCommittedDirSyncFailed
)

// ExportWriteResult captures both the commit state and any associated error.
type ExportWriteResult struct {
	State ExportWriteState
	Err   error
}

func writeAtomicContext(ctx context.Context, path string, data []byte, mode os.FileMode, syncDir func(string) error) ExportWriteResult {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ExportWriteResult{State: ExportUncommitted, Err: err}
		}
	}
	temp, err := stageAtomic(path, data, mode)
	if err != nil {
		return ExportWriteResult{State: ExportUncommitted, Err: err}
	}
	defer os.Remove(temp)
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ExportWriteResult{State: ExportUncommitted, Err: err}
		}
	}
	if err := os.Rename(temp, path); err != nil {
		return ExportWriteResult{State: ExportUncommitted, Err: err}
	}
	if syncDir == nil {
		syncDir = syncParentDirectory
	}
	if err := syncDir(path); err != nil {
		return ExportWriteResult{State: ExportCommittedDirSyncFailed, Err: err}
	}
	return ExportWriteResult{State: ExportCommitted}
}

// WriteExportRegularAtomicContext atomically writes data to path (refusing
// symlinks and non-regular files) with a final pre-rename cancellation check
// and explicit three-state commit reporting.
func WriteExportRegularAtomicContext(ctx context.Context, path string, data []byte, syncDir func(string) error) ExportWriteResult {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ExportWriteResult{State: ExportUncommitted, Err: err}
		}
	}
	info, err := os.Lstat(path)
	mode := os.FileMode(0644)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return ExportWriteResult{State: ExportUncommitted, Err: ErrConflict}
		}
		if perm := info.Mode().Perm(); perm != 0 {
			mode = perm
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ExportWriteResult{State: ExportUncommitted, Err: err}
	}
	return writeAtomicContext(ctx, path, data, mode, syncDir)
}

func writeValidatedReplaceContext(ctx context.Context, path string, data []byte, validate func(string, []byte) (string, error)) ExportWriteResult {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ExportWriteResult{State: ExportUncommitted, Err: err}
		}
	}
	absolute, err := validate(path, data)
	if err != nil {
		return ExportWriteResult{State: ExportUncommitted, Err: err}
	}
	return WriteExportRegularAtomicContext(ctx, absolute, data, syncParentDirectory)
}

func WriteExportHTMLContext(ctx context.Context, path string, data []byte) ExportWriteResult {
	return writeValidatedReplaceContext(ctx, path, data, validateHTMLExport)
}

func WriteExportPDFContext(ctx context.Context, path string, data []byte) ExportWriteResult {
	return writeValidatedReplaceContext(ctx, path, data, validatePDFExport)
}

func WriteExportDOCXContext(ctx context.Context, path string, data []byte) ExportWriteResult {
	return writeValidatedReplaceContext(ctx, path, data, validateDOCXExport)
}

func WriteExportPNGContext(ctx context.Context, path string, data []byte) ExportWriteResult {
	return writeValidatedReplaceContext(ctx, path, data, validatePNGExport)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	return writeAtomicContext(context.Background(), path, data, mode, syncParentDirectory).Err
}

func writeAtomicNew(path string, data []byte, mode os.FileMode) error {
	temp, err := stageAtomic(path, data, mode)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	if err := os.Link(temp, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrConflict
		}
		return err
	}
	return syncParentDirectory(path)
}

func syncParentDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func (snapshot Snapshot) SameLocation(path string) bool {
	if snapshot.Path == "" {
		return false
	}
	original, err := CanonicalLocation(snapshot.Path)
	if err != nil {
		return false
	}
	candidate, err := CanonicalLocation(path)
	return err == nil && candidate == original
}

// CanonicalLocation resolves the parent directory without following the file itself.
func CanonicalLocation(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	directory, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, filepath.Base(absolute)), nil
}
