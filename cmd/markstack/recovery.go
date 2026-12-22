package main

import (
	"os"
	"path/filepath"
	"sync/atomic"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editorcore"
	"markstack/internal/recoverycoord"
	"markstack/internal/session"
)

type snapshotWriter[Snapshot any] struct {
	*recoverycoord.SnapshotWriter[Snapshot]
	errors   chan error
	done     <-chan struct{}
	revision *atomic.Uint64
}

type recoveryWriter = snapshotWriter[session.RecoverySnapshot]

type recoveryCheckState = recoverycoord.CheckState[session.HistoryCursor]

var emptyRecoverySnapshot = session.RecoverySnapshot{Version: 1}

func newRecoveryWriter(save func(session.RecoverySnapshot) error, wake *vivaapp.Invalidator) *recoveryWriter {
	return newSnapshotWriter(save, wake)
}

func newSnapshotWriter[Snapshot any](save func(Snapshot) error, wake *vivaapp.Invalidator) *snapshotWriter[Snapshot] {
	var onWake func()
	if wake != nil {
		onWake = wake.Invalidate
	}
	inner := recoverycoord.NewSnapshotWriter(save, onWake)
	return &snapshotWriter[Snapshot]{
		SnapshotWriter: inner,
		errors:         inner.Errors(),
		done:           inner.Done(),
		revision:       inner.RevisionCounter(),
	}
}

type sessionDraftProvider struct {
	s    *session.Session
	rich *renderedEditor
}

// The composition belongs to the input method. Only include the committed
// part of an unflushed inline edit, and only on its original document revision.
func (p sessionDraftProvider) pendingInline(document *session.Document) (session.Patch, bool) {
	rich := p.rich
	if document == nil || rich == nil || !rich.active || rich.input == nil || rich.revealState.live == nil {
		return session.Patch{}, false
	}
	draft := rich.revealState.live
	if !draft.dirty || document.ID != draft.docID || document.CommittedText() != draft.baseSource {
		return session.Patch{}, false
	}
	view := rich.input.CommittedString()
	if !rich.liveDraftRegionIntact(draft, view) {
		return session.Patch{}, false
	}
	raw := view[draft.viewPrefix : len(view)-draft.viewSuffix]
	return session.Patch{Start: draft.span.Span.Start, End: draft.span.Span.End, Text: raw}, raw != draft.rawOriginal
}

func (p sessionDraftProvider) snapshot() session.RecoverySnapshot {
	doc := p.s.Current()
	if patch, ok := p.pendingInline(doc); ok {
		return p.s.RecoverySnapshotWithPatch(doc.ID, p.rich.revealState.live.baseSource, patch)
	}
	return p.s.RecoverySnapshot()
}

func (p sessionDraftProvider) Root() string {
	if p.s == nil {
		return ""
	}
	return p.s.Root
}

func (p sessionDraftProvider) TabCount() int {
	if p.s == nil {
		return 0
	}
	return len(p.s.Tabs)
}

func (p sessionDraftProvider) TabDirtyAt(index int) (recoverycoord.DraftSignature[session.HistoryCursor], bool, bool) {
	document := p.s.Tabs[index]
	var patch session.Patch
	var pending bool
	if index == p.s.Active {
		patch, pending = p.pendingInline(document)
	}
	if !document.Dirty() && !pending {
		return recoverycoord.DraftSignature[session.HistoryCursor]{}, false, false
	}
	history, available := document.EncodingHistory()
	sig := recoverycoord.DraftSignature[session.HistoryCursor]{
		ID:               document.ID,
		Path:             document.Path,
		Title:            document.Title,
		Body:             document.Editor.CommittedString(),
		Saved:            document.SavedText(),
		Newline:          document.Newline(),
		Location:         document.SavedLocation(),
		BOM:              document.HasBOM(),
		Conflict:         document.RecoveryConflict(),
		Encoding:         uint8(document.Encoding()),
		EncodingExplicit: document.EncodingExplicit(),
		EncodingHistory:  history,
		SourceAvailable:  available,
		PendingStart:     patch.Start,
		PendingEnd:       patch.End,
		PendingText:      patch.Text,
	}
	return sig, p.s.Current() == document, true
}

func (state *model) enableRecovery(store session.RecoveryStore) error {
	resolvedPath, err := state.persistence.recovery.ResolveStorePath(store.Path, state.runtime.isDetachedWindow)
	if err != nil {
		return err
	}
	store.Path = resolvedPath

	snapshot, err := store.Load()
	if err != nil {
		return err
	}
	if len(snapshot.Drafts) > 0 {
		if err := state.session.RestoreRecoveryWithOptions(snapshot, session.RestoreManifestOptions{
			DeferWorkspaceScan: state.runtime.desktop.deferWorkspaceScan,
		}); err != nil {
			return err
		}
		state.message = state.local("已恢复未保存草稿", "Unsaved drafts restored")
	}
	state.persistence.autoSave.recovered = make(map[int]string, len(snapshot.Drafts))
	if len(snapshot.Drafts) > 0 {
		for _, document := range state.session.Tabs {
			if document.Dirty() {
				state.persistence.autoSave.recovered[document.ID] = document.Editor.CommittedString()
			}
		}
	}
	state.persistence.recovery.SetLargeDocPolicy(editorcore.LargeDocumentStatsThreshold, 0)
	state.persistence.drafts.rich = &state.rich
	state.persistence.recovery.Start(state.session.RecoverySnapshot(), store.Save, state.invalidator.Invalidate)
	return nil
}

func (state *model) scheduleRecovery() {
	if !state.persistence.recovery.Active() {
		return
	}
	state.persistence.recovery.SetLargeDocPolicy(editorcore.LargeDocumentStatsThreshold, 0)
	state.persistence.drafts.s = state.session
	state.persistence.recovery.Schedule(&state.persistence.drafts, state.persistence.drafts.snapshot, emptyRecoverySnapshot)
}

func (state *persistenceState) flushRecovery(sess *session.Session) error {
	if !state.recovery.Active() {
		return nil
	}
	state.recovery.SetLargeDocPolicy(editorcore.LargeDocumentStatsThreshold, 0)
	state.drafts.s = sess
	return state.recovery.Flush(&state.drafts, state.drafts.snapshot, emptyRecoverySnapshot)
}

// retryDraftBackup queues the current committed drafts even if their text did
// not change since a failed attempt. It never flushes on the UI thread, commits
// IME, reloads a journal over current edits, or bypasses the store's protection.
// A nil result means queued; durable completion arrives through the writer.
func (state *persistenceState) retryDraftBackup(sess *session.Session, wake *vivaapp.Invalidator) error {
	var onWake func()
	if wake != nil {
		onWake = wake.Invalidate
	}
	state.recovery.SetLargeDocPolicy(editorcore.LargeDocumentStatsThreshold, 0)
	state.drafts.s = sess
	return state.recovery.Retry(&state.drafts, state.drafts.snapshot, emptyRecoverySnapshot, onWake)
}

func (state *persistenceState) stopRecovery(sess *session.Session) error {
	if !state.recovery.Active() {
		return nil
	}
	state.recovery.SetLargeDocPolicy(editorcore.LargeDocumentStatsThreshold, 0)
	state.drafts.s = sess
	return state.recovery.Stop(&state.drafts, state.drafts.snapshot, emptyRecoverySnapshot)
}

func (state *persistenceState) drainRecoveryErrors() {
	state.recovery.DrainErrors()
}

func defaultRecoveryStore() (session.RecoveryStore, error) {
	if path := os.Getenv("MARKSTACK_RECOVERY_PATH"); path != "" {
		return session.RecoveryStore{Path: path}, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return session.RecoveryStore{}, err
	}
	return session.RecoveryStore{Path: filepath.Join(root, "MarkStack", "recovery.json")}, nil
}

func recoveryEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_RECOVERY_PATH") != ""
}
