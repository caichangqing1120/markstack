package session

import (
	"encoding/binary"
	"hash/maphash"
	"reflect"

	"markstack/internal/editing"
)

const viewSelectionLimit = 1024

type viewSelectionEntry struct {
	revision   int
	selection  editing.Selection
	source     [32]byte
	undo, redo *ViewTarget
}

// This is view metadata, not an Undo stack: only the native editor changes
// source/history. A document owns its own (documentID, history boundary) ring.
// No entry retains source strings, ASTs or text replacement payloads.
type viewSelectionJournal struct {
	editor           Editor
	cursor           HistoryCursor
	hashCursor       HistoryCursor
	sourceHash       [32]byte
	revision         int
	entries          []viewSelectionEntry
	navigation       *ViewTarget
	navigationSource [32]byte
}

func (document *Document) initViewHistory() {
	document.trackLineEndingHistory()
	document.viewHistory = viewSelectionJournal{editor: document.Editor}
	cursor, _, ok := document.Editor.TrackHistory()
	if ok {
		document.viewHistory.cursor = cursor
	}
}

func (document *Document) syncViewHistory() bool {
	j := &document.viewHistory
	if j.editor != document.Editor {
		document.initViewHistory()
	}
	if j.cursor == (HistoryCursor{}) {
		return false
	}
	frames, cursor, ok := document.Editor.HistorySince(j.cursor)
	if !ok {
		// ClearHistory may start a fresh native generation. Expired/unprovable
		// producers fail closed: never restore a selection from another history.
		// An expired producer must not destroy document-owned projection metadata.
		// A fresh generation (ClearHistory) can bootstrap again and clears it.
		if cursor, _, fresh := document.Editor.TrackHistory(); fresh && cursor != j.cursor {
			document.initViewHistory()
			return document.viewHistory.cursor != (HistoryCursor{})
		}
		return false
	}
	j.cursor = cursor
	for _, frame := range frames {
		for _, step := range frame.Steps {
			switch step.Operation {
			case HistoryForward:
				j.revision = step.Context.Current
				if styles := document.lists; styles != nil && styles.pos < len(styles.history) {
					styles.history = styles.history[:styles.pos]
				}
				kept := j.entries[:0]
				for _, entry := range j.entries {
					if entry.revision < j.revision {
						kept = append(kept, entry)
					}
				}
				j.entries = kept
			case HistoryUndo:
				j.revision = step.Context.Current - 1
			case HistoryRedo:
				j.revision = step.Context.Current + 1
			case HistorySave:
				j.revision = step.Context.Current
			}
		}
	}
	return true
}

// RememberViewSelection attaches source/card/gap metadata to the current
// native history boundary. Engines may call it before/after ApplyPatches to
// enrich the default source selection. It never moves a caret or edits text.
func (document *Document) RememberViewSelection(selection editing.Selection) bool {
	if document.Composing() || selection.Validate(document.Text()) != nil || !document.syncViewHistory() {
		return false
	}
	document.storeViewSelection(selection, document.currentViewHash(true))
	return true
}

var viewHashSeed = maphash.MakeSeed()

func viewSourceHash(value string) [32]byte {
	var out [32]byte
	var h maphash.Hash
	h.SetSeed(viewHashSeed)
	h.WriteString(value)
	binary.LittleEndian.PutUint64(out[0:8], h.Sum64())
	binary.LittleEndian.PutUint64(out[8:16], uint64(len(value)))
	h.WriteByte(0x5a)
	binary.LittleEndian.PutUint64(out[16:24], h.Sum64())
	h.WriteByte(0xa5)
	binary.LittleEndian.PutUint64(out[24:32], h.Sum64())
	return out
}

// A single edit records native and rendered selections on both sides. The
// history cursor advances even when typing coalesces into an existing Undo
// unit. Only reuse the digest for a successfully synchronized frame.
func (document *Document) currentViewHash(tracked bool) [32]byte {
	j := &document.viewHistory
	if !tracked || document.Composing() {
		j.hashCursor = HistoryCursor{}
		return viewSourceHash(document.Text())
	}
	if j.hashCursor != j.cursor {
		j.sourceHash = viewSourceHash(document.Text())
		j.hashCursor = j.cursor
	}
	return j.sourceHash
}

func (document *Document) storeViewSelection(selection editing.Selection, source [32]byte) {
	j := &document.viewHistory
	for i := range j.entries {
		if j.entries[i].revision == j.revision && j.entries[i].source == source {
			j.entries[i].selection = selection
			return
		}
	}
	if len(j.entries) == viewSelectionLimit {
		copy(j.entries, j.entries[1:])
		j.entries = j.entries[:viewSelectionLimit-1]
	}
	j.entries = append(j.entries, viewSelectionEntry{revision: j.revision, selection: selection, source: source})
}

// ViewSelection reads metadata after any native Undo/Redo, including operations
// performed by the source/split view. Missing/expired metadata returns false;
// the caller falls back to the editor's own source selection.
func (document *Document) ViewSelection() (editing.Selection, bool) {
	if document.Composing() || !document.syncViewHistory() {
		return editing.Selection{}, false
	}
	j := &document.viewHistory
	for i := len(j.entries) - 1; i >= 0; i-- {
		if j.entries[i].revision == j.revision {
			return j.entries[i].selection, true
		}
	}
	return editing.Selection{}, false
}

func (document *Document) rememberNativeSelection(selection Range, before ...bool) {
	s := editing.TextSelection(document.Editor.ByteOffset(selection.Start), document.Editor.ByteOffset(selection.End))
	tracked := document.syncViewHistory()
	hash := document.currentViewHash(tracked)
	if tracked {
		previous, ok := document.ViewSelection()
		if !ok || previous.Anchor != s.Anchor || previous.Head != s.Head {
			document.storeViewSelection(s, hash)
		}
	}
	if len(before) == 0 {
		return
	}
	j := &document.viewHistory
	for i := range j.entries {
		e := &j.entries[i]
		if e.revision != j.revision || e.source != hash {
			continue
		}
		target := e.redo
		if before[0] {
			target = e.undo
		}
		if target != nil {
			target.nativeSelection = s
		}
	}
}

// ViewTarget describes a projection at a native history boundary. It contains
// coordinates and small syntax prefixes only, never document text or patches.
// Before and after targets are distinct: navigation between two edits must not
// replace the view reached by redoing the first edit.
type ViewTarget struct {
	nativeSelection      editing.Selection
	Selection            editing.Selection
	Index, Cell          int
	InputSelection       Range
	Virtual              *VirtualSelection
	Reveal, ContinueLink bool
	CrossBlock           bool
	LinkSourceEnd        int
	InlineExit           int
	BackspaceUndo        bool
}

type VirtualSelection struct {
	Kind              string
	Start, End, Depth int
	SuffixBytes       int
	Insert            string
	Literal           bool
	AfterListDeletion bool // Backspace can collapse this gap without consuming Undo.
}

// RememberViewTarget enriches one side of a native boundary. The document owns
// it across tabs and modes; replacing its Editor invalidates all metadata.
func (document *Document) RememberViewTarget(target ViewTarget, before bool) {
	if document.Composing() || target.Selection.ValidateKnownUTF8(document.Text()) != nil {
		return
	}
	if v := target.Virtual; v != nil {
		source := document.Text()
		if v.Start < 0 || v.End < v.Start || v.End > len(source) || v.SuffixBytes < 0 || v.SuffixBytes > v.End-v.Start || !sourceBoundary(source, v.Start) || !sourceBoundary(source, v.End) || !sourceBoundary(source, v.End-v.SuffixBytes) {
			return
		}
	}
	tracked := document.syncViewHistory()
	target.nativeSelection = editing.TextSelection(target.Selection.Anchor, target.Selection.Head)
	if !before {
		r := directedNativeSelection(document.Editor)
		target.nativeSelection = editing.TextSelection(document.Editor.ByteOffset(r.Start), document.Editor.ByteOffset(r.End))
	}
	j := &document.viewHistory
	hash := document.currentViewHash(tracked)
	for i := len(j.entries) - 1; i >= 0; i-- {
		e := &j.entries[i]
		if e.revision == j.revision && e.source == hash {
			copy := cloneViewTarget(target)
			if before {
				e.undo = &copy
			} else {
				e.redo = &copy
			}
			return
		}
	}
	document.storeViewSelection(target.Selection, hash)
	e := &j.entries[len(j.entries)-1]
	copy := cloneViewTarget(target)
	if before {
		e.undo = &copy
	} else {
		e.redo = &copy
	}
}

func cloneViewTarget(target ViewTarget) ViewTarget {
	if target.Virtual != nil {
		v := *target.Virtual
		target.Virtual = &v
	}
	return target
}

// ViewTarget restores presentation only. Even when the optional Viva producer
// expires at native trimming, a unique source fingerprint can recover a view;
// ambiguous/missing fingerprints fall back to the native source selection.
func (document *Document) ViewTarget(undo bool) (ViewTarget, bool) {
	if document.Composing() || !document.Editor.CanUndo() && !document.Editor.CanRedo() {
		return ViewTarget{}, false
	}
	tracked := document.syncViewHistory()
	j := &document.viewHistory
	hash := viewSourceHash(document.Text())
	r := directedNativeSelection(document.Editor)
	native := editing.TextSelection(document.Editor.ByteOffset(r.Start), document.Editor.ByteOffset(r.End))
	var found *ViewTarget
	for i := range j.entries {
		e := &j.entries[i]
		if e.source != hash || tracked && e.revision != j.revision {
			continue
		}
		target := e.redo
		if undo {
			target = e.undo
		}
		if target == nil || target.nativeSelection != native {
			continue
		}
		if found != nil && !reflect.DeepEqual(*found, *target) {
			return ViewTarget{}, false
		}
		found = target
	}
	if found == nil {
		return ViewTarget{}, false
	}
	return cloneViewTarget(*found), true
}

func (document *Document) RememberNavigationView(target ViewTarget) {
	document.syncViewHistory()
	document.viewHistory.navigation = &target
	document.viewHistory.navigationSource = viewSourceHash(document.Text())
}
func (document *Document) NavigationView() (ViewTarget, bool) {
	document.syncViewHistory()
	j := &document.viewHistory
	if j.navigation == nil || j.navigationSource != viewSourceHash(document.Text()) {
		return ViewTarget{}, false
	}
	return cloneViewTarget(*j.navigation), true
}
