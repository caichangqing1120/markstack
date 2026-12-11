package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

type snapshotWriter[Snapshot any] struct {
	save     func(Snapshot) error
	wake     *app.Invalidator
	queue    chan snapshotRequest[Snapshot]
	flush    chan chan error
	stop     chan chan error
	errors   chan error
	done     chan struct{}
	mutex    sync.Mutex
	closed   bool
	closeErr error
	revision atomic.Uint64
	result   atomic.Pointer[snapshotResult]
}

type snapshotRequest[Snapshot any] struct {
	value    Snapshot
	revision uint64
}

type snapshotResult struct {
	revision uint64
	err      error
}

type recoveryWriter = snapshotWriter[session.RecoverySnapshot]

func newRecoveryWriter(save func(session.RecoverySnapshot) error, wake *app.Invalidator) *recoveryWriter {
	return newSnapshotWriter(save, wake)
}

func newSnapshotWriter[Snapshot any](save func(Snapshot) error, wake *app.Invalidator) *snapshotWriter[Snapshot] {
	writer := &snapshotWriter[Snapshot]{
		save: save, wake: wake,
		queue: make(chan snapshotRequest[Snapshot], 1), flush: make(chan chan error), stop: make(chan chan error),
		errors: make(chan error, 1), done: make(chan struct{}),
	}
	go writer.run()
	return writer
}

func (writer *snapshotWriter[Snapshot]) Schedule(snapshot Snapshot) uint64 {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if writer.closed {
		return 0
	}
	request := snapshotRequest[Snapshot]{value: snapshot, revision: writer.revision.Add(1)}
	select {
	case writer.queue <- request:
	default:
		select {
		case <-writer.queue:
		default:
		}
		writer.queue <- request
	}
	return request.revision
}

// CurrentResult distinguishes a completed latest request from an older result
// that arrived while a newer snapshot was queued. Callers must check at consume
// time as well as write time; an already queued success can become stale.
func (writer *snapshotWriter[Snapshot]) CurrentResult() (error, bool) {
	result := writer.result.Load()
	if result == nil || result.revision != writer.revision.Load() {
		return nil, false
	}
	return result.err, true
}

func (writer *snapshotWriter[Snapshot]) Pending() bool {
	_, completed := writer.CurrentResult()
	return writer.revision.Load() != 0 && !completed
}

func (writer *snapshotWriter[Snapshot]) Flush() error {
	writer.mutex.Lock()
	if writer.closed {
		writer.mutex.Unlock()
		<-writer.done
		return writer.closeErr
	}
	acknowledge := make(chan error, 1)
	writer.flush <- acknowledge
	writer.mutex.Unlock()
	return <-acknowledge
}

func (writer *snapshotWriter[Snapshot]) Close() error {
	writer.mutex.Lock()
	if writer.closed {
		writer.mutex.Unlock()
		<-writer.done
		return writer.closeErr
	}
	writer.closed = true
	acknowledge := make(chan error, 1)
	writer.mutex.Unlock()
	writer.stop <- acknowledge
	err := <-acknowledge
	writer.mutex.Lock()
	writer.closeErr = err
	close(writer.done)
	writer.mutex.Unlock()
	return err
}

func (writer *snapshotWriter[Snapshot]) run() {
	var latest snapshotRequest[Snapshot]
	var pending bool
	var timer *time.Timer
	var tick <-chan time.Time
	drain := func() {
		for {
			select {
			case latest = <-writer.queue:
				pending = true
			default:
				return
			}
		}
	}
	write := func() error {
		drain()
		if !pending {
			return nil
		}
		for {
			attempt := latest
			err := writer.save(attempt.value)
			pending = err != nil
			writer.result.Store(&snapshotResult{revision: attempt.revision, err: err})
			select {
			case writer.errors <- err:
			default:
				select {
				case <-writer.errors:
				default:
				}
				select {
				case writer.errors <- err:
				default:
				}
			}
			if writer.wake != nil {
				writer.wake.Invalidate()
			}
			drain()
			if latest.revision == attempt.revision {
				return err
			}
		}
	}
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			tick = nil
		}
	}
	for {
		select {
		case latest = <-writer.queue:
			pending = true
			if timer == nil {
				timer = time.NewTimer(250 * time.Millisecond)
			} else {
				timer.Reset(250 * time.Millisecond)
			}
			tick = timer.C
		case <-tick:
			tick = nil
			_ = write()
		case acknowledge := <-writer.flush:
			stopTimer()
			acknowledge <- write()
		case acknowledge := <-writer.stop:
			stopTimer()
			acknowledge <- write()
			return
		}
	}
}

func (state *model) enableRecovery(store session.RecoveryStore) error {
	if !state.runtime.isDetachedWindow && store.Path != "" {
		path, err := filepath.Abs(store.Path)
		if err != nil {
			return err
		}
		state.persistence.recoveryBasePath = path
		store.Path = path
	}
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

type recoveryDraftKey struct {
	id                int
	path, title       string
	body, saved       string
	newline, location string
	bom, conflict     bool
	encoding          workspace.TextEncoding
	encodingExplicit  bool
	encodingHistory   text.HistoryCursor
	sourceAvailable   bool
}

type recoveryCheckState struct {
	initialized bool
	discarded   bool
	root        string
	activeID    int
	drafts      []recoveryDraftKey
}

func (check *recoveryCheckState) matches(s *session.Session, discarded bool) bool {
	if !check.initialized || check.discarded != discarded {
		return false
	}
	if discarded {
		return len(check.drafts) == 0
	}
	if check.root != s.Root {
		return false
	}
	activeID := 0
	current := s.Current()
	dirtyIndex := 0
	for _, document := range s.Tabs {
		if !document.Dirty() {
			continue
		}
		if dirtyIndex >= len(check.drafts) {
			return false
		}
		prev := check.drafts[dirtyIndex]
		dirtyIndex++
		history, available := document.EncodingHistory()
		if prev.id != document.ID ||
			prev.path != document.Path ||
			prev.title != document.Title ||
			prev.body != document.Editor.CommittedString() ||
			prev.saved != document.SavedText() ||
			prev.newline != document.Newline() ||
			prev.bom != document.HasBOM() ||
			prev.conflict != document.RecoveryConflict() ||
			prev.location != document.SavedLocation() ||
			prev.encoding != document.Encoding() || prev.encodingExplicit != document.EncodingExplicit() ||
			prev.encodingHistory != history || prev.sourceAvailable != available {
			return false
		}
		if current == document {
			activeID = document.ID
		}
	}
	if dirtyIndex != len(check.drafts) {
		return false
	}
	if activeID == 0 && len(check.drafts) > 0 {
		activeID = check.drafts[0].id
	}
	return check.activeID == activeID
}

func (check *recoveryCheckState) update(s *session.Session, discarded bool) {
	check.initialized = true
	check.discarded = discarded
	check.root = s.Root
	check.drafts = check.drafts[:0]
	check.activeID = 0
	if discarded {
		return
	}
	current := s.Current()
	for _, document := range s.Tabs {
		if !document.Dirty() {
			continue
		}
		history, available := document.EncodingHistory()
		check.drafts = append(check.drafts, recoveryDraftKey{
			id:       document.ID,
			path:     document.Path,
			title:    document.Title,
			body:     document.Editor.CommittedString(),
			saved:    document.SavedText(),
			newline:  document.Newline(),
			location: document.SavedLocation(),
			bom:      document.HasBOM(),
			conflict: document.RecoveryConflict(),
			encoding: document.Encoding(), encodingExplicit: document.EncodingExplicit(),
			encodingHistory: history, sourceAvailable: available,
		})
		if current == document {
			check.activeID = document.ID
		}
	}
	if check.activeID == 0 && len(check.drafts) > 0 {
		check.activeID = check.drafts[0].id
	}
}

func (state *model) hasLargeDirtyRecoveryDocument() bool {
	for _, document := range state.session.Tabs {
		if document.Dirty() && len(document.Editor.CommittedString()) >= largeDocumentStatsThreshold {
			return true
		}
	}
	return false
}

func (state *model) scheduleRecovery() {
	if state.persistence.recoveryWriter == nil {
		return
	}
	if !state.persistence.recoveryThrottledUntil.IsZero() && time.Now().Before(state.persistence.recoveryThrottledUntil) && state.hasLargeDirtyRecoveryDocument() {
		return
	}
	if state.persistence.recoveryCheck.matches(state.session, state.persistence.recoveryDiscarded) {
		return
	}
	state.persistence.recoveryCheck.update(state.session, state.persistence.recoveryDiscarded)
	snapshot := state.session.RecoverySnapshot()
	if state.persistence.recoveryDiscarded {
		snapshot = session.RecoverySnapshot{Version: 1}
	}
	if reflect.DeepEqual(snapshot, state.persistence.recoveryLast) {
		return
	}
	state.persistence.recoveryLast = snapshot
	if state.hasLargeDirtyRecoveryDocument() {
		state.persistence.recoveryThrottledUntil = time.Now().Add(time.Second)
	} else {
		state.persistence.recoveryThrottledUntil = time.Time{}
	}
	state.persistence.recoveryWriter.Schedule(snapshot)
}

func (state *model) flushRecovery() error {
	if state.persistence.recoveryWriter == nil {
		return nil
	}
	state.persistence.recoveryThrottledUntil = time.Time{}
	state.scheduleRecovery()
	return state.persistence.recoveryWriter.Flush()
}

// retryDraftBackup queues the current committed drafts even if their text did
// not change since a failed attempt. It never flushes on the UI thread, commits
// IME, reloads a journal over current edits, or bypasses the store's protection.
// A nil result means queued; durable completion arrives through the writer.
func (state *model) retryDraftBackup() error {
	writer := state.persistence.recoveryWriter
	if writer == nil {
		if state.persistence.recoveryLoadErr != nil {
			return state.persistence.recoveryLoadErr
		}
		return errors.New("draft backup is unavailable")
	}
	snapshot := state.session.RecoverySnapshot()
	if state.persistence.recoveryDiscarded {
		snapshot = session.RecoverySnapshot{Version: 1}
	}
	if writer.Schedule(snapshot) == 0 {
		return errors.New("draft backup writer is closed")
	}
	state.persistence.recoveryLast = snapshot
	state.persistence.recoveryCheck.update(state.session, state.persistence.recoveryDiscarded)
	state.persistence.recoveryThrottledUntil = time.Time{}
	state.invalidator.Invalidate()
	return nil
}

func (state *model) stopRecovery() error {
	if state.persistence.recoveryWriter == nil {
		return nil
	}
	state.persistence.recoveryThrottledUntil = time.Time{}
	state.scheduleRecovery()
	err := state.persistence.recoveryWriter.Close()
	state.persistence.recoveryWriter = nil
	return err
}

func (state *persistenceState) drainRecoveryErrors() {
	if state.recoveryWriter == nil {
		return
	}
	for {
		select {
		case <-state.recoveryWriter.errors:
			if err, current := state.recoveryWriter.CurrentResult(); current {
				state.recoveryWriteErr = err
			}
		default:
			return
		}
	}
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
