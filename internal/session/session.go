package session

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

var ErrPathRequired = errors.New("save as path required")
var ErrCompositionPending = errors.New("finish text composition before saving")

type Decision uint8

const (
	Save Decision = iota + 1
	Discard
	Cancel
)

type Action uint8

const (
	CloseTab Action = iota + 1
	SwitchWorkspace
	Quit
)

type dirtyStateCache struct {
	valid     bool
	editor    *text.Editor
	editRev   uint64
	composing bool
	savedRev  uint64
	dirty     bool
}

type Document struct {
	ID                    int
	Path                  string
	Title                 string
	Kind                  workspace.DocumentKind
	Editor                *text.Editor
	saved                 string
	savedRev              uint64
	savedRuneCount        int
	savePointEditor       *text.Editor
	savePointEditRev      uint64
	savePointHistory      text.HistoryCursor
	savePointHistoryOK    bool
	dirtyHistoryEpoch     text.HistoryCursor
	dirtyHistoryCursor    text.HistoryCursor
	dirtyHistoryValid     bool
	tentativeBaseValid    bool
	tentativeBaseBoundary int
	tentativeBaseBytes    int
	tentativeBaseDirty    bool
	dirtyCache            dirtyStateCache
	snapshot              workspace.Snapshot
	snapshotSHA256        [32]byte
	snapshotSHA256Done    bool
	recoveryConflict      bool
	recoveryExists        bool
	recoveryBaseline      [32]byte
	recoveryLocation      string
	viewHistory           viewSelectionJournal
	encoding              encodingJournal
	lineEndings           lineEndingJournal
	textCache             documentTextCache
}

func (document *Document) markCleanBaseline() {
	document.savedRev++
	document.savedRuneCount = utf8.RuneCountInString(document.saved)
	document.dirtyCache.valid = false
	document.tentativeBaseValid = false
	document.savePointEditor = nil
	document.savePointHistory = text.HistoryCursor{}
	document.savePointHistoryOK = false
	document.dirtyHistoryValid = false
	if document.Editor == nil || document.Encoding() != workspace.EncodingUTF8 {
		return
	}
	document.Editor.SetSavePoint()
	document.Editor.EnableTentativeComposition()
	document.savePointEditor = document.Editor
	document.savePointEditRev = document.Editor.TrackEdits()
	if epoch, _, ok := document.Editor.TrackHistory(); ok {
		document.savePointHistory = epoch
		document.savePointHistoryOK = true
		if _, latest, sinceOK := document.Editor.HistorySince(epoch); sinceOK {
			document.dirtyHistoryEpoch = epoch
			document.dirtyHistoryCursor = latest
			document.dirtyHistoryValid = true
		}
	}
}

func (document *Document) markDirtyBaseline() {
	document.savedRev++
	document.savedRuneCount = utf8.RuneCountInString(document.saved)
	document.dirtyCache.valid = false
	document.tentativeBaseValid = false
	document.savePointEditor = nil
	document.savePointHistory = text.HistoryCursor{}
	document.savePointHistoryOK = false
	document.dirtyHistoryValid = false
	if document.Editor != nil && document.Encoding() == workspace.EncodingUTF8 {
		document.Editor.EnableTentativeComposition()
	}
}

func (document *Document) tentativeDirtyFastPath(compRange text.Range) (dirty bool, ok bool) {
	editor := document.Editor
	if document.Encoding() != workspace.EncodingUTF8 || document.savePointEditor != editor || document.recoveryConflict || !document.dirtyHistoryValid {
		return false, false
	}
	epoch, _, epochOK := editor.TrackHistory()
	if !epochOK || epoch != document.dirtyHistoryEpoch {
		document.dirtyHistoryValid = false
		document.tentativeBaseValid = false
		return false, false
	}
	frames, latest, sinceOK := editor.HistorySince(document.dirtyHistoryCursor)
	if !sinceOK {
		document.dirtyHistoryValid = false
		document.tentativeBaseValid = false
		return false, false
	}
	document.dirtyHistoryCursor = latest
	if len(frames) == 0 {
		if document.dirtyCache.valid &&
			document.dirtyCache.editor == editor &&
			document.dirtyCache.composing &&
			document.dirtyCache.savedRev == document.savedRev {
			return document.dirtyCache.dirty, true
		}
		return false, false
	}
	last := frames[len(frames)-1]
	firstInsert := 0
	for firstInsert < len(last.Steps) && last.Steps[firstInsert].Operation == text.HistoryUndo {
		firstInsert++
	}
	if firstInsert >= len(last.Steps) {
		document.tentativeBaseValid = false
		return false, false
	}
	compStartByte := editor.ByteOffset(compRange.Start)
	compEndByte := editor.ByteOffset(compRange.End)
	compBytes := compEndByte - compStartByte
	insertedBytes := 0
	for i := firstInsert; i < len(last.Steps); i++ {
		step := last.Steps[i]
		if step.Operation != text.HistoryForward || step.Primitive != text.HistoryInsert ||
			step.Position < compStartByte || step.Position+step.Length > compEndByte {
			document.tentativeBaseValid = false
			return false, false
		}
		insertedBytes += step.Length
	}
	if insertedBytes != compBytes {
		document.tentativeBaseValid = false
		return false, false
	}
	firstStep := last.Steps[firstInsert]
	baseBoundary := firstStep.Context.Current - 1
	baseSave := firstStep.Context.Save
	baseBytes := firstStep.BeforeBytes
	if baseSave >= 0 && baseBoundary == baseSave && baseBytes == len(document.saved) {
		document.tentativeBaseValid = true
		document.tentativeBaseBoundary = baseBoundary
		document.tentativeBaseBytes = baseBytes
		document.tentativeBaseDirty = false
		return false, true
	}
	if baseBytes != len(document.saved) {
		document.tentativeBaseValid = true
		document.tentativeBaseBoundary = baseBoundary
		document.tentativeBaseBytes = baseBytes
		document.tentativeBaseDirty = true
		return true, true
	}
	if len(frames) == 1 && firstInsert > 0 &&
		document.tentativeBaseValid &&
		document.tentativeBaseBoundary == baseBoundary &&
		document.tentativeBaseBytes == baseBytes {
		return document.tentativeBaseDirty, true
	}
	document.tentativeBaseValid = true
	document.tentativeBaseBoundary = baseBoundary
	document.tentativeBaseBytes = baseBytes
	return false, false
}

func (document *Document) Text() string { _ = document.SyncEncoding(); return document.cachedText() }
func (document *Document) Dirty() bool {
	_ = document.SyncEncoding()
	editor := document.Editor
	if document.savedRev == 0 {
		document.savedRuneCount = utf8.RuneCountInString(document.saved)
		document.savedRev = 1
	}
	if document.Encoding() == workspace.EncodingUTF8 &&
		document.savePointEditor == editor &&
		!document.recoveryConflict &&
		!document.encoding.rawChanged &&
		editor.AtSavePoint() {
		if document.savePointHistoryOK {
			if epoch, _, ok := editor.TrackHistory(); ok && epoch == document.savePointHistory {
				return false
			}
		} else if editor.TrackEdits() == document.savePointEditRev {
			return false
		}
	}
	compRange, composing := editor.Composition()
	editRev := editor.TrackEdits()
	if document.dirtyCache.valid &&
		document.dirtyCache.editor == editor &&
		document.dirtyCache.editRev == editRev &&
		document.dirtyCache.composing == composing &&
		document.dirtyCache.savedRev == document.savedRev {
		return document.dirtyCache.dirty || document.encoding.rawChanged
	}
	if !composing {
		document.tentativeBaseValid = false
	}
	var dirty bool
	if !composing && editor.RuneCount() != document.savedRuneCount {
		dirty = true
	} else if composing && editor.TentativeCompositionActive() {
		if fastDirty, ok := document.tentativeDirtyFastPath(compRange); ok {
			dirty = fastDirty
		} else {
			committed := editor.CommittedString()
			dirty = len(committed) != len(document.saved) || committed != document.saved
			if document.tentativeBaseValid {
				document.tentativeBaseDirty = dirty
			}
		}
	} else {
		committed := editor.CommittedString()
		dirty = len(committed) != len(document.saved) || committed != document.saved
	}
	document.dirtyCache = dirtyStateCache{
		valid:     true,
		editor:    editor,
		editRev:   editRev,
		composing: composing,
		savedRev:  document.savedRev,
		dirty:     dirty,
	}
	return dirty || document.encoding.rawChanged
}
func (document *Document) Composing() bool {
	_, composing := document.Editor.Composition()
	return composing
}
func (document *Document) SavedLocation() string { return document.snapshot.Location() }
func (document *Document) VerifyDisk() error     { return workspace.Verify(document.snapshot) }
func (document *Document) ReadOnly() bool        { return document.snapshot.Preview }
func (document *Document) HasBOM() bool          { return document.snapshot.BOM }
func (document *Document) DiskSize() int64       { return document.snapshot.Size() }
func (document *Document) SavedRevision() workspace.DiskRevision {
	return document.snapshot.Revision()
}

func (document *Document) SavedText() string      { return document.saved }
func (document *Document) RecoveryConflict() bool { return document.recoveryConflict }

// ResetCleanContent sets an in-memory document's title, text, and saved baseline
// so read-only/showcase tabs (such as Welcome Guide) start clean until edited by the user.
func (document *Document) ResetCleanContent(title, body string) {
	document.Title = title
	document.Editor = text.NewEditor(body)
	document.saved = body
	document.initViewHistory()
	document.markCleanBaseline()
}
func (document *Document) SnapshotSHA256() [32]byte {
	if !document.snapshotSHA256Done {
		document.snapshotSHA256 = sha256.Sum256(document.snapshot.Bytes)
		document.snapshotSHA256Done = true
	}
	return document.snapshotSHA256
}

func (document *Document) MatchesSavedRevision(snapshot workspace.Snapshot) bool {
	return document.snapshot.SameRevision(snapshot)
}

func (document *Document) Newline() string {
	if document.lineEndings.editor != nil {
		document.syncLineEndingHistory()
		return document.lineEndings.current
	}
	return document.savedNewline()
}

// InitializeEmptyNewline sets the insertion policy for a newly created empty file
// or startup draft without creating content or changing existing editing history.
func (document *Document) InitializeEmptyNewline(newline string) {
	if document.Composing() || document.saved != "" || document.Editor.CommittedString() != "" || document.Editor.CanUndo() || document.Editor.CanRedo() {
		return
	}
	document.snapshot.Newline = newline
}

func (document *Document) FitsSavedSize(size int) bool {
	if document.snapshot.BOM {
		size += 3
	}
	return size <= workspace.MaxDocumentSize
}

func (document *Document) Replace(body string) {
	if document.ReadOnly() {
		return
	}
	_ = document.SyncEncoding()
	document.Editor.SetSelection(text.Range{Start: 0, End: document.Editor.RuneCount()})
	document.Editor.Insert(body)
	_ = document.SyncEncoding()
}

type RangeEditSelection struct {
	Before, After text.Range
}

func (document *Document) EditRange(start, end int, replacement string, exact ...RangeEditSelection) error {
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	value := document.Text()
	if start < 0 || end < start || end > len(value) || start < len(value) && !utf8.RuneStart(value[start]) || end < len(value) && !utf8.RuneStart(value[end]) || !utf8.ValidString(replacement) {
		return errors.New("invalid UTF-8 edit range")
	}
	if len(exact) != 0 {
		if len(exact) != 1 {
			return errors.New("invalid source selection")
		}
		return document.ApplyPatches([]Patch{{Start: start, End: end, Text: replacement}}, exact[0].Before, exact[0].After)
	}
	replacement = normalizedNewlines(replacement, document.Newline())
	document.Editor.SetSelection(text.Range{
		Start: document.Editor.RuneIndex(start), End: document.Editor.RuneIndex(end),
	})
	document.Editor.Insert(replacement)
	return nil
}

type Confirmation struct {
	Action   Action
	Document *Document
}

type confirmationApproval struct {
	editor *text.Editor
	body   string
}

type transition struct {
	action               Action
	index                int
	root                 string
	nodes                []workspace.Node
	approved             map[*Document]confirmationApproval
	pendingCompositions  map[*Document]bool
	projectedComposition func(*Document) bool
}

type Session struct {
	Root               string
	Nodes              []workspace.Node
	Tabs               []*Document
	Active             int
	NewDocumentNewline string
	nextID             int
	pending            *transition
}

func New() *Session {
	session := &Session{}
	session.NewDocument()
	return session
}

func (session *Session) Current() *Document {
	if session.Active < 0 || session.Active >= len(session.Tabs) {
		return nil
	}
	return session.Tabs[session.Active]
}

func foldedLocationKey(path string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// SameDocumentLocation reports whether a and b refer to the same document path,
// accounting for case-insensitive filesystems on macOS and Windows while keeping
// distinct files on case-sensitive volumes separate via os.SameFile.
func SameDocumentLocation(a, b string) bool {
	return sameDocumentLocation(a, b)
}

func sameDocumentLocation(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	cleanA := filepath.Clean(a)
	cleanB := filepath.Clean(b)
	if cleanA == cleanB {
		return true
	}
	cleanA = canonicalizeParentPath(cleanA)
	cleanB = canonicalizeParentPath(cleanB)
	if cleanA == cleanB {
		return true
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return false
	}
	if !strings.EqualFold(cleanA, cleanB) {
		return false
	}
	return samePathAnchor(cleanA, cleanB)
}

func canonicalizeParentPath(clean string) string {
	if abs, err := filepath.Abs(clean); err == nil {
		clean = filepath.Clean(abs)
	}
	dir := filepath.Dir(clean)
	if dir == clean {
		if resolved, err := filepath.EvalSymlinks(clean); err == nil {
			return filepath.Clean(resolved)
		}
		return clean
	}
	tail := filepath.Base(clean)
	cur := dir
	var parts []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for i := len(parts) - 1; i >= 0; i-- {
				out = filepath.Join(out, parts[i])
			}
			return filepath.Join(out, tail)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		parts = append(parts, filepath.Base(cur))
		cur = parent
	}
}

func samePathAnchor(a, b string) bool {
	if a == b {
		return true
	}
	curA, curB := a, b
	for {
		infoA, errA := os.Stat(curA)
		infoB, errB := os.Stat(curB)
		if errA == nil && errB == nil {
			if !os.SameFile(infoA, infoB) {
				return false
			}
			dirA, dirB := filepath.Dir(curA), filepath.Dir(curB)
			if dirA != curA && dirB != curB && dirA != dirB {
				dInfoA, dErrA := os.Stat(dirA)
				dInfoB, dErrB := os.Stat(dirB)
				if dErrA != nil || dErrB != nil || !os.SameFile(dInfoA, dInfoB) {
					return false
				}
			}
			return true
		}
		if !errors.Is(errA, os.ErrNotExist) || !errors.Is(errB, os.ErrNotExist) {
			return false
		}
		parentA, parentB := filepath.Dir(curA), filepath.Dir(curB)
		if parentA == curA || parentB == curB {
			return false
		}
		curA, curB = parentA, parentB
	}
}

func nextUntitledTitleFor(tabs []*Document, nodes []workspace.Node, ext string) string {
	used := make(map[string]bool, len(tabs))
	for _, tab := range tabs {
		if tab != nil {
			used[strings.ToLower(tab.Title)] = true
		}
	}
	for _, node := range nodes {
		if !node.Dir && node.Depth <= 1 && node.Name != "" {
			used[strings.ToLower(node.Name)] = true
		}
	}
	for n := 1; ; n++ {
		title := fmt.Sprintf("未命名-%d%s", n, ext)
		if !used[strings.ToLower(title)] {
			return title
		}
	}
}

func (session *Session) nextUntitledTitle(ext string) string {
	return nextUntitledTitleFor(session.Tabs, session.Nodes, ext)
}

func (session *Session) NewDocument() *Document {
	session.nextID++
	document := &Document{ID: session.nextID, Title: session.nextUntitledTitle(".md"), Kind: workspace.MarkdownKind, Editor: text.NewEditor(""), snapshot: workspace.Snapshot{Newline: session.NewDocumentNewline}}
	document.initViewHistory()
	document.markCleanBaseline()
	session.Tabs = append(session.Tabs, document)
	session.Active = len(session.Tabs) - 1
	return document
}

func (session *Session) NewRichHTML() *Document {
	document := session.NewDocument()
	document.Title = session.nextUntitledTitle(".mh")
	document.Kind = workspace.RichHTMLKind
	document.Editor = text.NewEditor("<p><br></p>")
	document.initViewHistory()
	document.markDirtyBaseline()
	return document
}

func (session *Session) NewPlainText() *Document {
	document := session.NewDocument()
	document.Title = session.nextUntitledTitle(".txt")
	document.Kind = workspace.PlainKind
	return document
}

func (session *Session) Open(path string) (*Document, error) {
	if err := session.OpenMany([]string{path}); err != nil {
		return nil, err
	}
	return session.Current(), nil
}

func (session *Session) OpenWorkspaceMarkdown(relative string) (*Document, error) {
	return session.openMarkdownWithin(session.Root, relative)
}

// OpenLinkedMarkdown confines a standalone tab's links to its own saved
// directory. Opening a sibling must not switch the active workspace.
func (session *Session) OpenLinkedMarkdown(relative string) (*Document, error) {
	current := session.Current()
	if current == nil {
		return nil, workspace.ErrOutsideWorkspace
	}
	root, _ := workspace.DocumentReferenceRoot(session.Root, current.Path)
	if root != session.Root {
		location, err := workspace.CanonicalLocation(current.Path)
		if err != nil || location != current.SavedLocation() {
			return nil, workspace.ErrOutsideWorkspace
		}
		root = filepath.Dir(location)
	}
	return session.openMarkdownWithin(root, relative)
}

func (session *Session) openMarkdownWithin(root, relative string) (*Document, error) {
	if session.pending != nil || root == "" {
		return nil, workspace.ErrOutsideWorkspace
	}
	snapshot, err := workspace.LoadWorkspaceMarkdownView(root, relative)
	if err != nil {
		return nil, err
	}
	for index, document := range session.Tabs {
		if sameDocumentLocation(document.Path, snapshot.Path) || sameDocumentLocation(document.SavedLocation(), snapshot.Location()) {
			session.Active = index
			return document, nil
		}
	}
	document := newDiskDocument(snapshot, workspace.MarkdownKind)
	session.nextID++
	document.ID = session.nextID
	session.Tabs = append(session.Tabs, document)
	session.Active = len(session.Tabs) - 1
	return document, nil
}

func newDiskDocument(snapshot workspace.Snapshot, kind workspace.DocumentKind) *Document {
	editor := text.NewEditor(snapshot.Text)
	editor.MoveTo(0, false)
	document := &Document{Path: snapshot.Path, Title: filepath.Base(snapshot.Path), Kind: kind, Editor: editor, saved: snapshot.Text, snapshot: snapshot}
	document.initViewHistory()
	document.initializeEncoding(nil)
	document.markCleanBaseline()
	return document
}

func (session *Session) OpenMany(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no documents to open")
	}
	if session.pending != nil {
		return errors.New("another document transition is pending")
	}
	exact := make(map[string][]*Document, len(session.Tabs)+len(paths))
	known := make(map[string][]*Document, len(session.Tabs)+len(paths))
	matchBucket := func(bucket map[string][]*Document, target string, get func(*Document) string) *Document {
		for _, doc := range bucket[foldedLocationKey(target)] {
			if sameDocumentLocation(get(doc), target) {
				return doc
			}
		}
		return nil
	}
	for _, document := range session.Tabs {
		if document.Path != "" {
			k := foldedLocationKey(document.Path)
			exact[k] = append(exact[k], document)
			if location := document.snapshot.Location(); location != "" {
				lk := foldedLocationKey(location)
				known[lk] = append(known[lk], document)
			}
		}
	}
	var additions []*Document
	var last *Document
	for _, candidate := range paths {
		path, err := filepath.Abs(candidate)
		if err != nil {
			return err
		}
		kind := workspace.KindOf(path)
		if kind == workspace.UnsupportedKind {
			return fmt.Errorf("unsupported document: %s", path)
		}
		if document := matchBucket(exact, path, func(d *Document) string { return d.Path }); document != nil {
			last = document
			continue
		}
		location, err := workspace.CanonicalLocation(path)
		if err != nil {
			return err
		}
		if document := matchBucket(known, location, func(d *Document) string { return d.snapshot.Location() }); document != nil {
			last = document
			continue
		}
		snapshot, err := workspace.LoadView(path)
		if err != nil {
			return err
		}
		document := newDiskDocument(snapshot, kind)
		pk := foldedLocationKey(path)
		exact[pk] = append(exact[pk], document)
		if snapLoc := snapshot.Location(); snapLoc != "" {
			lk := foldedLocationKey(snapLoc)
			known[lk] = append(known[lk], document)
		}
		additions = append(additions, document)
		last = document
	}
	for _, document := range additions {
		session.nextID++
		document.ID = session.nextID
		session.Tabs = append(session.Tabs, document)
	}
	for index, document := range session.Tabs {
		if document == last {
			session.Active = index
			break
		}
	}
	return nil
}

// Manifest snapshots tab positions without storing any document body.
func (session *Session) Manifest() SessionManifest {
	manifest := SessionManifest{Version: manifestVersion, Root: session.Root}
	for _, document := range session.Tabs {
		if document.Path == "" && !document.Dirty() {
			continue
		}
		committedRunes := document.Editor.RuneCount()
		if document.Composing() {
			committedRunes = utf8.RuneCountInString(document.Editor.CommittedString())
		}
		caret := max(0, min(document.Editor.Caret(), committedRunes))
		manifest.Tabs = append(manifest.Tabs, SessionTab{ID: document.ID, Path: document.Path, Caret: caret, Dirty: document.Dirty(), Encoding: document.Encoding(), EncodingExplicit: document.EncodingExplicit()})
		if session.Current() == document {
			manifest.ActiveID = document.ID
		}
	}
	return manifest
}

// RestoreManifestOptions controls startup restoration behavior.
type RestoreManifestOptions struct {
	DeferWorkspaceScan bool
}

var (
	manifestLoadView   = workspace.LoadView
	manifestLoadViewAs = workspace.LoadViewAs
)

// RestoreManifest merges clean disk tabs with already restored dirty drafts.
func (session *Session) RestoreManifest(manifest SessionManifest) ([]string, error) {
	return session.RestoreManifestWithOptions(manifest, RestoreManifestOptions{})
}

// RestoreManifestWithOptions merges clean disk tabs with already restored dirty
// drafts, optionally deferring the initial workspace.Scan until after first paint.
func (session *Session) RestoreManifestWithOptions(manifest SessionManifest, opts RestoreManifestOptions) ([]string, error) {
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	recovered := make(map[int]*Document)
	type recoveredLoc struct {
		location string
		doc      *Document
	}
	recoveredLocations := make(map[string][]recoveredLoc)
	previousActive := session.Current()
	for _, document := range session.Tabs {
		if !document.Dirty() {
			continue
		}
		recovered[document.ID] = document
		if location := document.recoveryLocation; location != "" {
			k := foldedLocationKey(location)
			recoveredLocations[k] = append(recoveredLocations[k], recoveredLoc{location: location, doc: document})
		} else if location := document.snapshot.Location(); location != "" {
			k := foldedLocationKey(location)
			recoveredLocations[k] = append(recoveredLocations[k], recoveredLoc{location: location, doc: document})
		}
	}
	tabs := make([]*Document, 0, len(manifest.Tabs)+len(recovered))
	used := make(map[*Document]bool, len(recovered))
	locations := make(map[string][]string, len(manifest.Tabs))
	hasLocation := func(target string) bool {
		for _, seen := range locations[foldedLocationKey(target)] {
			if sameDocumentLocation(seen, target) {
				return true
			}
		}
		return false
	}
	addLocation := func(target string) {
		k := foldedLocationKey(target)
		locations[k] = append(locations[k], target)
	}
	carets := make(map[*Document]int, len(recovered))
	var warnings []string
	active, nextID := -1, 0
	for _, entry := range manifest.Tabs {
		location := ""
		if entry.Path != "" {
			if canonical, err := workspace.CanonicalLocation(entry.Path); err == nil {
				location = canonical
			}
		}
		if location != "" && hasLocation(location) {
			warnings = append(warnings, entry.Path)
			continue
		}
		document := recovered[entry.ID]
		if document == nil && location != "" {
			for _, candidate := range recoveredLocations[foldedLocationKey(location)] {
				if sameDocumentLocation(candidate.location, location) {
					document = candidate.doc
					break
				}
			}
		}
		if document == nil && entry.Dirty {
			warnings = append(warnings, entry.Path)
			continue
		}
		if document == nil {
			var (
				loaded workspace.Snapshot
				err    error
			)
			if entry.EncodingExplicit {
				loaded, err = manifestLoadViewAs(entry.Path, entry.Encoding)
			} else {
				loaded, err = manifestLoadView(entry.Path)
			}
			if err != nil {
				warnings = append(warnings, entry.Path)
				continue
			}
			document = newDiskDocument(loaded, workspace.KindOf(entry.Path))
			document.ID = entry.ID
			location = loaded.Location()
			if location != "" && hasLocation(location) {
				warnings = append(warnings, entry.Path)
				continue
			}
		}
		if used[document] {
			warnings = append(warnings, entry.Path)
			continue
		}
		used[document] = true
		if location != "" {
			addLocation(location)
		}
		carets[document] = max(0, min(entry.Caret, document.Editor.RuneCount()))
		tabs = append(tabs, document)
		if entry.ID == manifest.ActiveID {
			active = len(tabs) - 1
		}
		nextID = max(nextID, document.ID)
	}
	for _, document := range session.Tabs {
		if !document.Dirty() || used[document] {
			continue
		}
		tabs = append(tabs, document)
		nextID = max(nextID, document.ID)
	}
	if active < 0 {
		for index, document := range tabs {
			if document == previousActive {
				active = index
				break
			}
		}
	}
	if active < 0 {
		active = 0
	}
	root, nodes := manifest.Root, []workspace.Node(nil)
	if session.Root != "" && len(recovered) > 0 {
		root = session.Root
	}
	if root != "" {
		requested := root
		canonical, err := filepath.EvalSymlinks(root)
		if err == nil {
			root = canonical
			if opts.DeferWorkspaceScan {
				info, statErr := os.Stat(root)
				if statErr != nil {
					err = statErr
				} else if !info.IsDir() {
					err = errors.New("workspace root is not a directory")
				}
			} else {
				nodes, err = workspace.Scan(root)
			}
		}
		if err != nil {
			warnings = append(warnings, requested)
			root = ""
		}
	}
	if len(tabs) == 0 {
		nextID++
		emptyDoc := &Document{ID: nextID, Title: nextUntitledTitleFor(nil, nodes, ".md"), Kind: workspace.MarkdownKind, Editor: text.NewEditor("")}
		emptyDoc.initViewHistory()
		emptyDoc.markCleanBaseline()
		tabs = append(tabs, emptyDoc)
	}
	for _, document := range tabs {
		if document.viewHistory.editor != document.Editor {
			document.initViewHistory()
		}
	}
	for document, caret := range carets {
		document.Editor.MoveTo(caret, false)
	}
	session.Root, session.Nodes = root, nodes
	session.Tabs, session.Active, session.nextID = tabs, active, nextID
	session.pending = nil
	return warnings, nil
}

func (session *Session) Save(index int, path string) error {
	if index < 0 || index >= len(session.Tabs) {
		return errors.New("document is not open")
	}
	document := session.Tabs[index]
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if session.hasPendingComposition(document) {
		return ErrCompositionPending
	}
	if path == "" {
		path = document.Path
	}
	if path == "" {
		return ErrPathRequired
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if kind := workspace.KindOf(path); kind == workspace.UnsupportedKind || kind != document.Kind {
		return fmt.Errorf("cannot save %s as a different document format: %s", document.Title, path)
	}
	if document.recoveryConflict && document.snapshot.SameLocation(path) {
		return workspace.ErrConflict
	}
	saveLocation := path
	if canonical, locErr := workspace.CanonicalLocation(path); locErr == nil && canonical != "" {
		saveLocation = canonical
	}
	for otherIndex, other := range session.Tabs {
		if otherIndex != index && other.Path != "" && (sameDocumentLocation(other.Path, path) || sameDocumentLocation(other.SavedLocation(), saveLocation)) {
			return errors.New("file is already open in another tab")
		}
	}
	snapshot := document.snapshot
	if !snapshot.SameLocation(path) {
		snapshot = workspace.Snapshot{Path: path, BOM: document.snapshot.BOM, Newline: document.snapshot.Newline, Encoding: document.snapshot.Encoding, EncodingExplicit: document.snapshot.EncodingExplicit}
		if _, err := os.Lstat(path); err == nil {
			return workspace.ErrConflict
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	encoded, err := document.EncodeCurrent()
	if err != nil {
		return err
	}
	next, err := workspace.Write(snapshot, encoded)
	if err != nil {
		return err
	}
	session.finishSave(document, next, path)
	return nil
}

func (session *Session) finishSave(document *Document, next workspace.Snapshot, path string) {
	if !strings.ContainsAny(next.Text, "\r\n") {
		next.Newline = document.Newline()
	}
	// A leading U+FEFF inserted as text must not become an implicit metadata BOM.
	if document.Encoding() == workspace.EncodingUTF8 || document.Encoding() == workspace.EncodingUTF16LE || document.Encoding() == workspace.EncodingUTF16BE {
		next.BOM = document.HasBOM()
		next.Text = document.Editor.CommittedString()
	}
	document.snapshot = next
	document.snapshotSHA256Done = false
	document.recoveryConflict = false
	document.recoveryExists = false
	document.recoveryBaseline = [32]byte{}
	document.recoveryLocation = ""
	document.Path = path
	document.Title = filepath.Base(path)
	document.Kind = workspace.KindOf(path)
	document.saved = document.Text()
	document.encoding.rawChanged = false
	document.markCleanBaseline()
	if session.Root != "" {
		if nodes, err := workspace.Scan(session.Root); err == nil {
			session.Nodes = nodes
		}
	}
}

func (session *Session) hasPendingComposition(document *Document) bool {
	return document.Composing() || session.pending != nil && session.pending.projectedComposition != nil && session.pending.projectedComposition(document)
}

func (session *Session) Reload(document *Document, observed workspace.DiskRevision, discardDraft bool) error {
	return session.reload(document, observed, discardDraft, false)
}

// ReloadSynced detects the encoding of a replaced remote file rather than
// carrying the previous file's explicit decoding choice onto different bytes.
func (session *Session) ReloadSynced(document *Document, observed workspace.DiskRevision, discardDraft bool) error {
	return session.reload(document, observed, discardDraft, true)
}

func (session *Session) reload(document *Document, observed workspace.DiskRevision, discardDraft, detectEncoding bool) error {
	if document == nil || session.pending != nil || session.indexOf(document) < 0 || document.Path == "" || !observed.Available() {
		return workspace.ErrConflict
	}
	if document.Composing() {
		return ErrCompositionPending
	}
	if document.Dirty() && !discardDraft {
		return ErrDirtyDocument
	}
	var (
		snapshot workspace.Snapshot
		err      error
	)
	if document.EncodingExplicit() && !detectEncoding {
		snapshot, err = workspace.LoadViewAs(document.Path, document.Encoding())
	} else {
		snapshot, err = workspace.LoadView(document.Path)
	}
	if err != nil {
		return err
	}
	if !snapshot.Revision().Same(observed) || !workspace.ReadDiskRevision(document.Path).Same(observed) {
		return workspace.ErrConflict
	}
	reloaded := newDiskDocument(snapshot, document.Kind)
	reloaded.ID = document.ID
	reloaded.Editor.MoveTo(min(document.Editor.Caret(), reloaded.Editor.RuneCount()), false)
	*document = *reloaded
	return nil
}

func (session *Session) Pending() *Confirmation {
	if session.pending == nil {
		return nil
	}
	for _, document := range session.Tabs {
		if session.NeedsConfirmation(document) {
			return &Confirmation{Action: session.pending.action, Document: document}
		}
	}
	return nil
}

func (session *Session) NeedsConfirmation(document *Document) bool {
	if session.pending == nil || document == nil || session.indexOf(document) < 0 {
		return false
	}
	if session.pending.action == CloseTab && session.Tabs[session.pending.index] != document {
		return false
	}
	if approval, approved := session.pending.approved[document]; approved && approval.editor == document.Editor && approval.body == document.Editor.CommittedString() {
		return false
	}
	return document.Dirty() || session.hasPendingComposition(document) || session.pending.pendingCompositions[document]
}

func (session *Session) RequestClose(index int) bool {
	if index < 0 || index >= len(session.Tabs) || session.pending != nil {
		return false
	}
	if session.Tabs[index].Dirty() || session.Tabs[index].Composing() {
		session.pending = &transition{action: CloseTab, index: index, approved: make(map[*Document]confirmationApproval)}
		return false
	}
	if doc := session.Tabs[0]; len(session.Tabs) == 1 && doc.Path == "" && doc.Kind == workspace.MarkdownKind && doc.Text() == "" {
		return true
	}
	session.close(index)
	return true
}

func (session *Session) close(index int) {
	session.Tabs = slices.Delete(session.Tabs, index, index+1)
	if session.Active >= len(session.Tabs) {
		session.Active = len(session.Tabs) - 1
	} else if session.Active > index {
		session.Active--
	}
	if len(session.Tabs) == 0 {
		session.NewDocument()
	}
}

func (session *Session) RequestWorkspace(root string) (bool, error) {
	if session.pending != nil {
		return false, errors.New("another transition is pending")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return false, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return false, err
	}
	nodes, err := workspace.Scan(root)
	if err != nil {
		return false, err
	}
	if root == session.Root {
		session.Nodes = nodes
		return true, nil
	}
	transition := &transition{action: SwitchWorkspace, root: root, nodes: nodes, approved: make(map[*Document]confirmationApproval)}
	session.pending = transition
	if session.Pending() != nil {
		return false, nil
	}
	session.apply()
	return true, nil
}

func (session *Session) CloseWorkspace() (bool, error) {
	if session.pending != nil {
		return false, errors.New("another transition is pending")
	}
	if session.Root == "" && len(session.Nodes) == 0 {
		return false, nil
	}
	session.Root = ""
	session.Nodes = nil
	return true, nil
}

func (session *Session) RequestQuit() bool {
	return session.RequestQuitWithPending(nil)
}

func (session *Session) RequestQuitWithPending(projectedComposition func(*Document) bool) bool {
	if session.pending != nil {
		return false
	}
	next := &transition{action: Quit, approved: make(map[*Document]confirmationApproval), projectedComposition: projectedComposition}
	if projectedComposition != nil {
		next.pendingCompositions = make(map[*Document]bool)
		for _, document := range session.Tabs {
			if projectedComposition(document) {
				next.pendingCompositions[document] = true
			}
		}
	}
	session.pending = next
	if session.Pending() != nil {
		return false
	}
	session.pending = nil
	return true
}

func (session *Session) Resolve(decision Decision, saveAsPath string) (bool, error) {
	confirmation := session.Pending()
	if confirmation == nil {
		return false, errors.New("no confirmation is pending")
	}
	if decision == Cancel {
		session.pending = nil
		return false, nil
	}
	if decision == Save {
		index := session.indexOf(confirmation.Document)
		if err := session.Save(index, saveAsPath); err != nil {
			return false, err
		}
	} else if decision != Discard {
		return false, errors.New("invalid confirmation choice")
	}
	session.pending.approved[confirmation.Document] = confirmationApproval{editor: confirmation.Document.Editor, body: confirmation.Document.Editor.CommittedString()}
	if session.Pending() != nil {
		return false, nil
	}
	session.apply()
	return true, nil
}

func (session *Session) indexOf(document *Document) int {
	for index, candidate := range session.Tabs {
		if candidate == document {
			return index
		}
	}
	return -1
}

func (session *Session) apply() {
	transition := session.pending
	session.pending = nil
	switch transition.action {
	case CloseTab:
		session.close(transition.index)
	case SwitchWorkspace:
		session.Root = transition.root
		session.Nodes = transition.nodes
		session.Tabs = nil
		session.nextID = 0
		session.NewDocument()
	}
}
