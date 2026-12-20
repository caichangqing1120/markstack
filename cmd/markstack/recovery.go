package main

import (
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"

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

type recoveryCheckState = recoverycoord.CheckState[text.HistoryCursor]

var emptyRecoverySnapshot = session.RecoverySnapshot{Version: 1}

func newRecoveryWriter(save func(session.RecoverySnapshot) error, wake *app.Invalidator) *recoveryWriter {
	return newSnapshotWriter(save, wake)
}

func newSnapshotWriter[Snapshot any](save func(Snapshot) error, wake *app.Invalidator) *snapshotWriter[Snapshot] {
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
	s *session.Session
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

func (p sessionDraftProvider) TabDirtyAt(index int) (recoverycoord.DraftSignature[text.HistoryCursor], bool, bool) {
	document := p.s.Tabs[index]
	if !document.Dirty() {
		return recoverycoord.DraftSignature[text.HistoryCursor]{}, false, false
	}
	history, available := document.EncodingHistory()
	sig := recoverycoord.DraftSignature[text.HistoryCursor]{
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
	}
	return sig, p.s.Current() == document, true
}

func (state *persistenceState) recoveryCoord() recoverycoord.Coordinator[session.RecoverySnapshot, text.HistoryCursor] {
	var writer *recoverycoord.SnapshotWriter[session.RecoverySnapshot]
	if state.recoveryWriter != nil {
		writer = state.recoveryWriter.SnapshotWriter
	}
	return recoverycoord.CoordinatorFromState(recoverycoord.State[session.RecoverySnapshot, text.HistoryCursor]{
		Writer:            writer,
		BasePath:          state.recoveryBasePath,
		LoadErr:           state.recoveryLoadErr,
		WriteErr:          state.recoveryWriteErr,
		Last:              state.recoveryLast,
		Check:             state.recoveryCheck,
		ThrottledUntil:    state.recoveryThrottledUntil,
		Discarded:         state.recoveryDiscarded,
		LargeDocThreshold: largeDocumentStatsThreshold,
	})
}

func (state *persistenceState) applyRecoveryCoord(coord *recoverycoord.Coordinator[session.RecoverySnapshot, text.HistoryCursor]) {
	exported := coord.ExportState()
	if exported.Writer == nil {
		state.recoveryWriter = nil
	}
	state.recoveryBasePath = exported.BasePath
	state.recoveryLoadErr = exported.LoadErr
	state.recoveryWriteErr = exported.WriteErr
	state.recoveryLast = exported.Last
	state.recoveryCheck = exported.Check
	state.recoveryThrottledUntil = exported.ThrottledUntil
	state.recoveryDiscarded = exported.Discarded
}

func (state *model) enableRecovery(store session.RecoveryStore) error {
	coord := state.persistence.recoveryCoord()
	resolvedPath, err := coord.ResolveStorePath(store.Path, state.runtime.isDetachedWindow)
	if err != nil {
		return err
	}
	store.Path = resolvedPath
	state.persistence.applyRecoveryCoord(&coord)

	snapshot, err := store.Load()
	if err != nil {
		return err
	}
	if len(snapshot.Drafts) > 0 {
		if err := state.session.RestoreRecovery(snapshot); err != nil {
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
	state.persistence.recoveryLast = state.session.RecoverySnapshot()
	state.persistence.recoveryWriter = newRecoveryWriter(store.Save, &state.invalidator)
	return nil
}

func (state *model) scheduleRecovery() {
	if state.persistence.recoveryWriter == nil {
		return
	}
	coord := state.persistence.recoveryCoord()
	coord.Schedule(sessionDraftProvider{s: state.session}, state.session.RecoverySnapshot, emptyRecoverySnapshot)
	state.persistence.applyRecoveryCoord(&coord)
}

func (state *model) flushRecovery() error {
	if state.persistence.recoveryWriter == nil {
		return nil
	}
	coord := state.persistence.recoveryCoord()
	err := coord.Flush(sessionDraftProvider{s: state.session}, state.session.RecoverySnapshot, emptyRecoverySnapshot)
	state.persistence.applyRecoveryCoord(&coord)
	return err
}

// retryDraftBackup queues the current committed drafts even if their text did
// not change since a failed attempt. It never flushes on the UI thread, commits
// IME, reloads a journal over current edits, or bypasses the store's protection.
// A nil result means queued; durable completion arrives through the writer.
func (state *model) retryDraftBackup() error {
	coord := state.persistence.recoveryCoord()
	err := coord.Retry(sessionDraftProvider{s: state.session}, state.session.RecoverySnapshot, emptyRecoverySnapshot, state.invalidator.Invalidate)
	state.persistence.applyRecoveryCoord(&coord)
	return err
}

func (state *model) stopRecovery() error {
	if state.persistence.recoveryWriter == nil {
		return nil
	}
	coord := state.persistence.recoveryCoord()
	err := coord.Stop(sessionDraftProvider{s: state.session}, state.session.RecoverySnapshot, emptyRecoverySnapshot)
	state.persistence.applyRecoveryCoord(&coord)
	return err
}

func (state *persistenceState) drainRecoveryErrors() {
	if state.recoveryWriter == nil {
		return
	}
	coord := state.recoveryCoord()
	coord.DrainErrors()
	state.applyRecoveryCoord(&coord)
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
