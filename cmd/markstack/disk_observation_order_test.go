package main

import (
	"path/filepath"
	"testing"
	"time"

	"markstack/internal/diskwatch"
	"markstack/internal/workspace"
)

func TestDiskWatchDelayedBatchCannotUndoSynchronousObservation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.md")
	writeFileAtomic(t, path, []byte("base"))
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	s.preferences.ExternalChangePolicy = "prompt"
	if !s.openFile(path) {
		t.Fatal("open failed")
	}
	doc := s.session.Current()
	watch := &s.persistence.diskWatch
	watch.poller.Stop()
	watch.poller = diskwatch.NewPoller(diskwatch.Config{Interval: time.Hour, WatcherInterval: time.Hour})
	watch.syncedTargets = nil
	s.syncDiskWatch()
	writeFileAtomic(t, path, []byte("first change"))
	delayed := watch.poller.PollNow()
	if len(delayed) != 1 {
		t.Fatal("expected one delayed observation")
	}
	writeFileAtomic(t, path, []byte("second change"))
	observed := s.observeDisk(doc, false)
	if !observed.observed.Same(workspace.ReadDiskRevision(doc.Path)) {
		t.Fatal("second change not observed")
	}
	observed.ignored = true
	watch.entries[doc] = observed
	watch.applyObservations(s, delayed)
	if got := watch.entries[doc]; !got.ignored || !got.observed.Same(observed.observed) {
		t.Fatal("queued callback restored an older revision or reopened the ignored banner")
	}
	if changes := watch.poller.PollNow(); len(changes) != 0 {
		t.Fatalf("older UI callback caused a duplicate update: %+v", changes)
	}
	writeFileAtomic(t, path, []byte("third change"))
	watch.applyObservations(s, watch.poller.PollNow())
	if got := watch.entries[doc]; got.ignored || !got.observed.Same(workspace.ReadDiskRevision(doc.Path)) {
		t.Fatal("next real update was suppressed")
	}
}
