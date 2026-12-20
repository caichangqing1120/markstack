package main

import (
	"errors"
	"sync/atomic"
	"testing"

	"markstack/internal/session"
)

func TestRecoveryRetryActionStaysPendingUntilLatestBackupFinishes(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	var attempts atomic.Int32
	release := make(chan struct{})
	state.persistence.recovery.SetWriter(newRecoveryWriter(func(session.RecoverySnapshot) error {
		if attempts.Add(1) == 1 {
			return errors.New("disk temporarily unavailable")
		}
		<-release
		return nil
	}, &state.invalidator).SnapshotWriter)
	t.Cleanup(func() { close(release) })
	state.session.Current().Replace("keep this draft")
	if err := state.flushRecovery(); err == nil {
		t.Fatal("expected an initial disk failure")
	}
	state.persistence.drainRecoveryErrors()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	id := controlTree.ID(page, "recovery-retry")
	if _, ok := findHitBounds(driver, id); !ok {
		t.Fatal("persistent backup warning has no retry action")
	}
	clickID(t, driver, id)
	if state.persistence.recovery.WriteErr() == nil || !state.persistence.recovery.Pending() || !hasText(driver, "备份中") {
		t.Fatal("queued retry was reported as durable or lost its pending state")
	}
}
