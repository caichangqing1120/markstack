package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/text"
	"markstack/internal/session"
)

func TestRetryDraftBackupUsesLatestCommittedSnapshotAndRetriesUnchangedFailure(t *testing.T) {
	state := newModel()
	attempts := 0
	var saved string
	state.persistence.recovery.SetWriter(newRecoveryWriter(func(snapshot session.RecoverySnapshot) error {
		attempts++
		if attempts == 1 {
			return errors.New("disk unavailable")
		}
		saved = snapshot.Drafts[0].Body
		return nil
	}, nil).SnapshotWriter)
	defer state.stopRecovery()
	doc := state.session.Current()
	doc.Replace("first")
	if err := state.flushRecovery(); err == nil {
		t.Fatal("initial failure was ignored")
	}
	state.persistence.drainRecoveryErrors()
	if state.persistence.recovery.WriteErr() == nil {
		t.Fatal("missing backup failure")
	}
	if err := state.retryDraftBackup(); err != nil {
		t.Fatal(err)
	}
	if err := state.persistence.recovery.Writer().Flush(); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || saved != "first" {
		t.Fatalf("unchanged retry attempts=%d saved=%q", attempts, saved)
	}
	doc.Replace("latest committed")
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	doc.Editor.SetMarkedText("preedit", text.Range{})
	if err := state.retryDraftBackup(); err != nil {
		t.Fatal(err)
	}
	if err := state.persistence.recovery.Writer().Flush(); err != nil {
		t.Fatal(err)
	}
	if saved != "latest committed" || !doc.Composing() {
		t.Fatalf("retry committed IME or saved old/marked text: %q", saved)
	}
	doc.Editor.CancelComposition()
	state.persistence.drainRecoveryErrors()
	if state.persistence.recovery.WriteErr() != nil {
		t.Fatal(state.persistence.recovery.WriteErr())
	}
}

func TestRetryDraftBackupIgnoresOlderAsyncResultWhileLatestIsPending(t *testing.T) {
	state := newModel()
	oldStarted, newStarted := make(chan struct{}), make(chan struct{})
	oldRelease, newRelease := make(chan struct{}), make(chan struct{})
	var mutex sync.Mutex
	var writes []string
	state.persistence.recovery.SetWriter(newRecoveryWriter(func(snapshot session.RecoverySnapshot) error {
		body := snapshot.Drafts[0].Body
		if body == "old" {
			close(oldStarted)
			<-oldRelease
		}
		if body == "latest" {
			close(newStarted)
			<-newRelease
		}
		mutex.Lock()
		writes = append(writes, body)
		mutex.Unlock()
		return nil
	}, nil).SnapshotWriter)
	defer state.stopRecovery()
	state.session.Current().Replace("old")
	state.scheduleRecovery()
	flushed := make(chan error, 1)
	go func() { flushed <- state.persistence.recovery.Writer().Flush() }()
	select {
	case <-oldStarted:
	case <-time.After(time.Second):
		t.Fatal("old writer did not start")
	}
	state.session.Current().Replace("latest")
	warning := errors.New("latest backup is not durable")
	state.persistence.recovery.SetWriteErr(warning)
	if err := state.retryDraftBackup(); err != nil {
		t.Fatal(err)
	}
	close(oldRelease)
	select {
	case <-newStarted:
	case <-time.After(time.Second):
		t.Fatal("latest snapshot did not start")
	}
	state.persistence.drainRecoveryErrors()
	if state.persistence.recovery.WriteErr() != warning {
		t.Fatal("older success cleared the latest backup warning")
	}
	close(newRelease)
	if err := <-flushed; err != nil {
		t.Fatal(err)
	}
	if err := state.persistence.recovery.Writer().Flush(); err != nil {
		t.Fatal(err)
	}
	state.persistence.drainRecoveryErrors()
	if state.persistence.recovery.WriteErr() != nil {
		t.Fatal(state.persistence.recovery.WriteErr())
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(writes) != 2 || writes[1] != "latest" {
		t.Fatalf("writes=%q", writes)
	}
}

func TestRetryDraftBackupKeepsCorruptJournal(t *testing.T) {
	for _, payload := range []string{"{broken", `{"version":99,"drafts":[]}`} {
		t.Run(payload, func(t *testing.T) {
			store := session.RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}
			state := newModel()
			if err := state.enableRecovery(store); err != nil {
				t.Fatal(err)
			}
			defer state.stopRecovery()
			if err := os.MkdirAll(filepath.Dir(store.Path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(store.Path, []byte(payload), 0600); err != nil {
				t.Fatal(err)
			}
			state.session.Current().Replace("latest draft")
			if err := state.retryDraftBackup(); err != nil {
				t.Fatal(err)
			}
			if err := state.persistence.recovery.Writer().Flush(); !errors.Is(err, session.ErrCorruptRecovery) {
				t.Fatalf("retry=%v", err)
			}
			got, err := os.ReadFile(store.Path)
			if err != nil || !bytes.Equal(got, []byte(payload)) {
				t.Fatalf("protected journal changed: %q err=%v", got, err)
			}
			if state.session.Current().Editor.CommittedString() != "latest draft" {
				t.Fatal("failed retry changed the draft")
			}
		})
	}
	state := newModel()
	state.persistence.recovery.SetLoadErr(session.ErrCorruptRecovery)
	if err := state.retryDraftBackup(); !errors.Is(err, session.ErrCorruptRecovery) || state.persistence.recovery.Active() {
		t.Fatalf("load failure was bypassed: %v", err)
	}
}

func TestRetryDraftBackupIgnoresSuccessQueuedBeforeANewerRequest(t *testing.T) {
	state := newModel()
	release := make(chan struct{})
	state.persistence.recovery.SetWriter(newRecoveryWriter(func(snapshot session.RecoverySnapshot) error {
		if snapshot.Drafts[0].Body == "latest" {
			<-release
		}
		return nil
	}, nil).SnapshotWriter)
	defer state.stopRecovery()
	state.session.Current().Replace("old")
	if err := state.flushRecovery(); err != nil {
		t.Fatal(err)
	}
	// Keep the old success notification queued until a new request exists.
	warning := errors.New("latest not saved yet")
	state.persistence.recovery.SetWriteErr(warning)
	state.session.Current().Replace("latest")
	if err := state.retryDraftBackup(); err != nil {
		t.Fatal(err)
	}
	state.persistence.drainRecoveryErrors()
	if state.persistence.recovery.WriteErr() != warning || !state.persistence.recovery.Pending() {
		close(release)
		t.Fatal("queued old success was applied to a newer request")
	}
	close(release)
	if err := state.persistence.recovery.Writer().Flush(); err != nil {
		t.Fatal(err)
	}
	state.persistence.drainRecoveryErrors()
	if state.persistence.recovery.WriteErr() != nil || state.persistence.recovery.Pending() {
		t.Fatal("latest success stayed pending")
	}
}
