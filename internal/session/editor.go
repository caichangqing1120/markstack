package session

import (
	"errors"

	"markstack/internal/editing"
	"markstack/internal/grapheme"
)

// Range is a half-open rune range in the editor buffer. It is an unnamed
// struct so a text.Range value converts to and from it at call sites without
// importing a GUI text implementation.
type Range = editing.RuneRange

// Edit is one recorded primitive replacement in the editor's edit journal.
type Edit = struct {
	Start, Removed, Inserted int
}

// Replacement changes one half-open rune range in the editor's source text.
type Replacement struct {
	Range Range
	Text  string
}

// ReplaceRangesOptions mirrors the native batch replacement contract.
type ReplaceRangesOptions struct {
	Forward        bool
	AfterSelection *Range
	AfterUndoValue *uint64
	ApplyUnchanged bool
	RequireUndo    bool
}

// ErrUndoBudget reports that a replacement batch would exceed the retained
// Undo history budget; text and history are unchanged.
var ErrUndoBudget = errors.New("replacement exceeds the retained Undo history budget")

// HistoryCursor is an opaque, comparable native history boundary. The zero
// value denotes an absent boundary. The application adapter wraps the concrete
// editor cursor; session logic only compares and passes it back.
type HistoryCursor struct {
	value any
}

// HistoryCursorOf wraps a concrete cursor produced by the editor adapter.
func HistoryCursorOf(value any) HistoryCursor { return HistoryCursor{value: value} }

// Value returns the concrete cursor, or nil for the zero boundary.
func (cursor HistoryCursor) Value() any { return cursor.value }

// IsZero reports whether the cursor denotes an absent boundary.
func (cursor HistoryCursor) IsZero() bool { return cursor.value == nil }

// Equal reports whether two cursors denote the same boundary.
func (cursor HistoryCursor) Equal(other HistoryCursor) bool { return cursor.value == other.value }

// HistoryOperation is the operation that accepted a history step.
type HistoryOperation uint8

const (
	HistoryForward HistoryOperation = iota + 1
	HistoryUndo
	HistoryRedo
	HistorySave
)

// HistoryPrimitive is the text primitive a history step recorded.
type HistoryPrimitive uint8

const (
	HistoryNoPrimitive HistoryPrimitive = iota
	HistoryDelete
	HistoryInsert
)

// HistoryContext samples primitive boundaries, separately from Undo units.
type HistoryContext struct {
	Current, Save, Detach    int
	RetainedFrom, RetainedTo int
	Collecting               bool
}

// HistoryStep is an accepted UTF-8 byte primitive or a metadata-only Save.
type HistoryStep struct {
	Operation               HistoryOperation
	Primitive               HistoryPrimitive
	Position, Length        int
	BeforeBytes, AfterBytes int
	Context                 HistoryContext
}

// HistoryFrame is one complete native operation with its accepted steps.
type HistoryFrame struct {
	From, To                HistoryCursor
	BeforeBytes, AfterBytes int
	Steps                   []HistoryStep
}

// CompositionPhase is the tentative-composition event phase.
type CompositionPhase uint8

const (
	CompositionNone CompositionPhase = iota
	CompositionUpdate
	CompositionResult
	CompositionCommit
	CompositionCancel
	CompositionEmptyCommit
)

// UTF16Range is a raw native UTF-16 start/length pair.
type UTF16Range struct {
	Start, Length int
}

// CompositionEvent is the editor ingress for tentative composition.
type CompositionEvent struct {
	Phase               CompositionPhase
	Text                string
	Selected            Range
	Replacement         Range
	HasReplacement      bool
	ReplacementUTF16    UTF16Range
	HasReplacementUTF16 bool
}

// Editor is the text editing capability a document needs. The application
// layer supplies the concrete implementation; the session domain never
// imports a GUI text toolkit.
type Editor interface {
	String() string
	CommittedString() string
	RuneCount() int
	RuneIndex(offset int) int
	ByteOffset(index int) int
	Caret() int
	Selection() Range
	SetSelection(selection Range)
	Composition() (Range, bool)
	ApplyComposition(event CompositionEvent) bool
	SetMarkedText(value string, selected Range)
	CancelComposition() bool
	Unmark()
	Insert(value string)
	Paste(value string)
	MoveTo(index int, extend bool)
	Backspace()
	DeleteBackward() bool
	DeleteForward() bool
	Undo() bool
	Redo() bool
	CanUndo() bool
	CanRedo() bool
	BreakUndoGroup()
	ClearHistory()
	ReplaceRange(target Range, value string)
	ReplaceRangesWith(edits []Replacement, options ReplaceRangesOptions) error
	ValidateReplaceRanges(edits []Replacement, options ReplaceRangesOptions) error
	SetSavePoint()
	AtSavePoint() bool
	EnableTentativeComposition() bool
	DisableTentativeComposition() bool
	TentativeCompositionActive() bool
	TentativeCompositionEnabled() bool
	TrackEdits() uint64
	EditsSince(cursor uint64, dst []Edit) ([]Edit, uint64, bool)
	TrackHistory() (HistoryCursor, int, bool)
	HistorySince(cursor HistoryCursor) ([]HistoryFrame, HistoryCursor, bool)
	TrackUndoValue(initial uint64) bool
	UndoValue() (uint64, bool)
}

var editorFactory func(initial string) Editor

// SetEditorFactory installs the application adapter that creates editors.
func SetEditorFactory(factory func(initial string) Editor) {
	editorFactory = factory
}

func newEditor(initial string) Editor {
	if editorFactory == nil {
		panic("session: editor factory is not installed")
	}
	return editorFactory(initial)
}

func nextGraphemeBoundary(value string, from int) int {
	return grapheme.Next(value, from)
}
