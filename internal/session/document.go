package session

import (
	"crypto/sha256"
	"errors"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/workspace"
)

var ErrPathRequired = errors.New("save as path required")
var ErrCompositionPending = editing.ErrCompositionPending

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
	editor    Editor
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
	Editor                Editor
	saved                 string
	savedRev              uint64
	savedRuneCount        int
	savePointEditor       Editor
	savePointEditRev      uint64
	dirtyHistoryEpoch     HistoryCursor
	dirtyHistoryCursor    HistoryCursor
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
	lists                 *listJournal
	fences                *fenceOptions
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
	document.dirtyHistoryValid = false
	if document.Editor == nil || document.Encoding() != workspace.EncodingUTF8 {
		return
	}
	document.Editor.SetSavePoint()
	document.Editor.EnableTentativeComposition()
	document.savePointEditor = document.Editor
	document.savePointEditRev = document.Editor.TrackEdits()
	if epoch, _, ok := document.Editor.TrackHistory(); ok {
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
	document.dirtyHistoryValid = false
	if document.Editor != nil && document.Encoding() == workspace.EncodingUTF8 {
		document.Editor.EnableTentativeComposition()
	}
}
func (document *Document) tentativeDirtyFastPath(compRange Range) (dirty bool, ok bool) {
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
	for firstInsert < len(last.Steps) && last.Steps[firstInsert].Operation == HistoryUndo {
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
		if step.Operation != HistoryForward || step.Primitive != HistoryInsert ||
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
		editor.AtSavePoint() &&
		editor.TrackEdits() == document.savePointEditRev {
		return false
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
	document.Editor = newEditor(body)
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
	if (document.lists != nil || document.fences != nil) && body != document.Text() {
		// A complete replacement is a different draft, even when its
		// first marker happens to share the same byte prefix.
		document.lists = nil
		document.fences = nil
	}
	_ = document.SyncEncoding()
	document.Editor.SetSelection(Range{Start: 0, End: document.Editor.RuneCount()})
	document.Editor.Insert(body)
	_ = document.SyncEncoding()
}

type RangeEditSelection struct {
	Before, After Range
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
	document.Editor.SetSelection(Range{
		Start: document.Editor.RuneIndex(start), End: document.Editor.RuneIndex(end),
	})
	document.Editor.Insert(replacement)
	return nil
}
