package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
	"markstack/internal/workspace"
)

type encodingOperation struct {
	position          int
	removed, inserted workspace.SourceFragments
}
type encodingInsertion struct {
	position  int
	fragments workspace.SourceFragments
}
type encodingJournal struct {
	editor      *text.Editor
	cursor      text.HistoryCursor
	source      *workspace.SourceMap
	ops         map[int]encodingOperation
	first, last int
	committed   string
	err         error
	insertions  []encodingInsertion
	rawChanged  bool
}

func (document *Document) Encoding() workspace.TextEncoding { return document.snapshot.Encoding }
func (document *Document) EncodingExplicit() bool           { return document.snapshot.EncodingExplicit }

// EncodingHistory distinguishes equal text backed by different original bytes
// without encoding the whole document during recovery's unchanged-state check.
func (document *Document) EncodingHistory() (text.HistoryCursor, bool) {
	err := document.SyncEncoding()
	return document.encoding.cursor, err == nil
}

func (document *Document) initializeEncoding(source *workspace.SourceMap) {
	if document.Encoding() == workspace.EncodingUTF8 {
		document.encoding = encodingJournal{}
		return
	}
	if source == nil {
		var err error
		source, err = document.snapshot.SourceMap()
		if err != nil {
			document.encoding = encodingJournal{editor: document.Editor, err: workspace.ErrSourceProvenance}
			return
		}
	}
	if !document.Editor.EnableTentativeComposition() {
		document.encoding = encodingJournal{editor: document.Editor, err: workspace.ErrSourceProvenance}
		return
	}
	cursor, size, ok := document.Editor.TrackHistory()
	document.encoding = encodingJournal{editor: document.Editor, cursor: cursor, source: source, ops: make(map[int]encodingOperation), committed: document.Editor.CommittedString()}
	if !ok || size != source.Len() {
		document.encoding.err = workspace.ErrSourceProvenance
	} else {
		document.refreshEncodingRawDirty()
	}
}

// Text equality alone cannot distinguish two valid byte spellings of a GB
// character. Recompute only after a native state change reaches saved text;
// ordinary Dirty calls read the cached result without encoding the document.
func (document *Document) refreshEncodingRawDirty() {
	j := &document.encoding
	j.rawChanged = false
	if j.committed != document.saved || j.source == nil || j.err != nil {
		return
	}
	if !document.recoveryConflict {
		equal, err := j.source.MatchesBytes(j.committed, document.snapshot.Bytes)
		j.rawChanged, j.err = !equal, err
		return
	}
	raw, err := j.source.Encode(j.committed)
	if err != nil {
		j.err = err
		return
	}
	j.rawChanged = sha256.Sum256(raw) != document.recoveryBaseline
}

// SyncEncoding consumes native committed primitives. It neither edits the text
// nor creates Undo actions. Preedit stays exclusively in the native editor.
func (document *Document) SyncEncoding() error {
	if document.lineEndings.editor != nil {
		document.syncLineEndingHistory()
	}
	if document.Encoding() == workspace.EncodingUTF8 {
		return nil
	}
	if document.Composing() {
		return nil
	}
	j := &document.encoding
	current := document.Editor.CommittedString()
	if j.editor != document.Editor {
		if j.source != nil && j.committed == current {
			source := j.source
			document.initializeEncoding(source)
		} else if current == document.snapshot.Text {
			document.initializeEncoding(nil)
		} else {
			document.encoding = encodingJournal{editor: document.Editor, err: workspace.ErrSourceProvenance}
		}
		j = &document.encoding
	}
	if j.err != nil {
		return j.err
	}
	frames, cursor, ok := document.Editor.HistorySince(j.cursor)
	if !ok {
		if current == j.committed {
			if fresh, size, valid := document.Editor.TrackHistory(); valid && fresh != j.cursor && size == j.source.Len() {
				j.cursor = fresh
				j.ops = make(map[int]encodingOperation)
				j.first, j.last = 0, 0
				return nil
			}
		}
		j.err = workspace.ErrSourceProvenance
		return j.err
	}
	if len(frames) == 0 && current != j.committed {
		j.err = workspace.ErrSourceProvenance
		return j.err
	}
	for _, frame := range frames {
		for _, step := range frame.Steps {
			if step.Primitive == text.HistoryNoPrimitive {
				continue
			}
			if j.source.Len() != step.BeforeBytes {
				j.err = workspace.ErrSourceProvenance
				return j.err
			}
			var err error
			switch step.Operation {
			case text.HistoryForward:
				key := step.Context.Current
				for boundary := max(key, j.first); boundary <= j.last; boundary++ {
					delete(j.ops, boundary)
				}
				if j.first == 0 || key < j.first {
					j.first = key
				}
				j.last = key
				op := encodingOperation{position: step.Position}
				if step.Primitive == text.HistoryDelete {
					op.removed, err = j.source.Splice(step.Position, step.Position+step.Length, workspace.SourceFragments{})
				} else if step.Primitive == text.HistoryInsert {
					op.inserted = workspace.NewSourceFragments(step.Length)
					for i, insertion := range j.insertions {
						if insertion.position == step.Position && insertion.fragments.Len() == step.Length {
							op.inserted = insertion.fragments
							j.insertions = append(j.insertions[:i], j.insertions[i+1:]...)
							break
						}
					}
					_, err = j.source.Splice(step.Position, step.Position, op.inserted)
				} else {
					err = workspace.ErrSourceProvenance
				}
				if err == nil {
					j.ops[key] = op
				}
			case text.HistoryUndo, text.HistoryRedo:
				key := step.Context.Current
				if step.Operation == text.HistoryRedo {
					key++
				}
				op, exists := j.ops[key]
				if !exists || op.position != step.Position {
					err = workspace.ErrSourceProvenance
					break
				}
				remove, insert := op.inserted, op.removed
				if step.Operation == text.HistoryRedo {
					remove, insert = op.removed, op.inserted
				}
				if remove.Len()+insert.Len() != step.Length {
					err = workspace.ErrSourceProvenance
					break
				}
				_, err = j.source.Splice(op.position, op.position+remove.Len(), insert)
			default:
				err = workspace.ErrSourceProvenance
			}
			if err != nil || j.source.Len() != step.AfterBytes {
				j.err = workspace.ErrSourceProvenance
				return j.err
			}
			for j.first <= j.last && j.first <= step.Context.RetainedFrom {
				delete(j.ops, j.first)
				j.first++
			}
			for j.last >= j.first && j.last > step.Context.RetainedTo {
				delete(j.ops, j.last)
				j.last--
			}
		}
	}
	if j.source.Len() != len(current) {
		j.err = workspace.ErrSourceProvenance
		return j.err
	}
	j.cursor = cursor
	j.committed = current
	if len(frames) > 0 {
		document.refreshEncodingRawDirty()
	}
	return nil
}

// RestoreEncodedSnapshot restores a local-history revision in the current
// encoding as one native Undo action. Its raw fragments remain authoritative
// through subsequent edits, Undo/Redo, Save and crash recovery. A different
// encoding or BOM requires an explicit conversion rather than a history edit.
func (document *Document) RestoreEncodedSnapshot(raw []byte) error {
	if document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if document.Composing() {
		return ErrCompositionPending
	}
	decoded, err := workspace.DecodeTextAs(raw, document.Encoding())
	if err == nil && decoded.BOM && !document.HasBOM() && (document.Encoding() == workspace.EncodingUTF16LE || document.Encoding() == workspace.EncodingUTF16BE) {
		decoded, err = workspace.DecodeTextWithBOMPolicy(raw, document.Encoding(), false)
	}
	if err != nil {
		return err
	}
	if decoded.BOM != document.HasBOM() {
		return errors.New("snapshot byte-order mark differs from the current document")
	}
	if err := document.SyncEncoding(); err != nil {
		return err
	}
	if current, err := document.EncodeCurrent(); err == nil && bytes.Equal(current, raw) {
		return nil
	}
	before := directedNativeSelection(document.Editor)
	after := text.Range{Start: min(before.Start, utf8.RuneCountInString(decoded.Text)), End: min(before.End, utf8.RuneCountInString(decoded.Text))}
	edits := []text.Replacement{{Range: text.Range{End: document.Editor.RuneCount()}, Text: decoded.Text}}
	if !document.trackLineEndingHistory() {
		return ErrLineEndingHistoryUnavailable
	}
	newline := document.Newline()
	if strings.Contains(decoded.Text, "\r\n") {
		newline = "\r\n"
	} else if strings.ContainsAny(decoded.Text, "\r\n") {
		newline = "\n"
	}
	beforeChoice := document.Newline()
	afterChoice := lineEndingUndoValue(newline)
	options := text.ReplaceRangesOptions{AfterSelection: &after, AfterUndoValue: &afterChoice}
	if err := document.Editor.ValidateReplaceRanges(edits, options); err != nil {
		return err
	}
	if document.Encoding() != workspace.EncodingUTF8 {
		fragments, err := workspace.NewSourceMap(decoded).Slice(0, len(decoded.Text))
		if err != nil {
			return err
		}
		document.encoding.insertions = []encodingInsertion{{position: 0, fragments: fragments}}
		defer func() { document.encoding.insertions = nil }()
	}
	document.rememberNativeSelection(before, true)
	document.Editor.BreakUndoGroup()
	if err := document.Editor.ReplaceRangesWith(edits, options); err != nil {
		return err
	}
	document.Editor.BreakUndoGroup()
	if document.lineEndings.baseline == "" {
		document.lineEndings.baseline = beforeChoice
	}
	document.rememberNativeSelection(after, false)
	return document.SyncEncoding()
}
func (document *Document) EncodeCurrent() ([]byte, error) {
	if document.Composing() {
		return nil, ErrCompositionPending
	}
	if err := document.SyncEncoding(); err != nil {
		return nil, err
	}
	value := document.Editor.CommittedString()
	if document.Encoding() == workspace.EncodingUTF8 {
		return workspace.EncodeText(value, workspace.EncodingUTF8, document.HasBOM())
	}
	return document.encoding.source.Encode(value)
}

// applyEncodedSourceSliceEdits attaches C2's already validated source fragments
// to the same native insertion primitives, without another text/Undo owner.
func (document *Document) applyEncodedSourceSliceEdits(source string, edits []editing.SourceSliceEdit, nativeApply func() error) error {
	if document.Encoding() == workspace.EncodingUTF8 {
		return nativeApply()
	}
	if err := document.SyncEncoding(); err != nil {
		return err
	}
	if document.Editor.CommittedString() != source {
		return workspace.ErrSourceProvenance
	}
	var insertions []encodingInsertion
	for _, edit := range edits {
		var fragments workspace.SourceFragments
		for _, fragment := range edit.Fragments {
			copied, err := document.encoding.source.Slice(fragment.Start, fragment.End)
			if err != nil {
				return err
			}
			fragments = fragments.Append(copied).Append(workspace.NewSourceFragments(len(fragment.Suffix)))
		}
		if fragments.Len() > 0 {
			insertions = append(insertions, encodingInsertion{edit.Start, fragments})
		}
	}
	document.encoding.insertions = insertions
	defer func() { document.encoding.insertions = nil }()
	if err := nativeApply(); err != nil {
		return err
	}
	return document.SyncEncoding()
}

func (session *Session) ReopenEncoding(index int, kind workspace.TextEncoding) error {
	if index < 0 || index >= len(session.Tabs) || session.pending != nil {
		return workspace.ErrConflict
	}
	document := session.Tabs[index]
	if session.hasPendingComposition(document) {
		return ErrCompositionPending
	}
	if document.Dirty() {
		return ErrDirtyDocument
	}
	if document.Path == "" {
		return ErrPathRequired
	}
	snapshot, err := workspace.LoadViewAs(document.Path, kind)
	if err != nil {
		return err
	}
	if !document.SavedRevision().Same(snapshot.Revision()) {
		return workspace.ErrConflict
	}
	reopened := newDiskDocument(snapshot, document.Kind)
	reopened.ID = document.ID
	reopened.Editor.MoveTo(min(document.Editor.Caret(), reopened.Editor.RuneCount()), false)
	*document = *reopened
	return nil
}
func (session *Session) SaveUTF8Copy(index int, path string) error {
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
		return ErrPathRequired
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if workspace.KindOf(absolute) != document.Kind {
		return errors.New("UTF-8 copy must keep the document format")
	}
	if _, err := os.Lstat(absolute); err == nil {
		return workspace.ErrConflict
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	value, err := workspace.EncodeText(document.Editor.CommittedString(), workspace.EncodingUTF8, document.HasBOM())
	if err != nil {
		return err
	}
	_, err = workspace.Write(workspace.Snapshot{Path: absolute}, value)
	return err
}
