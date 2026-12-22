package diskwatch

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func TestPollerDoesNotRewindAnObservationDuringRead(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	writeFileAtomic(t, a, []byte("base"))
	writeFileAtomic(t, b, []byte("other"))
	first := Target{DocID: 1, Path: a, Baseline: workspace.ReadDiskRevision(a)}
	second := Target{DocID: 2, Path: b, Baseline: workspace.ReadDiskRevision(b)}
	read := make(chan struct{})
	resume := make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	var once sync.Once
	var batch []Observation
	p := NewPoller(Config{
		Interval: time.Hour,
		ReadRevision: func(name string) workspace.DiskRevision {
			rev := workspace.ReadDiskRevision(name)
			if name == a {
				once.Do(func() {
					close(read)
					<-resume
				})
			}
			return rev
		},
		OnChange: func(_ context.Context, changed []Observation) { batch = changed },
	})
	t.Cleanup(p.Stop)
	defer release()
	p.Sync([]Target{first, second}, false)
	writeFileAtomic(t, a, []byte("first external update"))
	writeFileAtomic(t, b, []byte("second file also changed"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.pollOnce(context.Background())
	}()
	select {
	case <-read:
	case <-time.After(3 * time.Second):
		t.Fatal("file read did not start")
	}
	writeFileAtomic(t, a, []byte("newer revision accepted on the UI thread"))
	latest := workspace.ReadDiskRevision(a)
	p.RecordObserved(first.DocID, a, first.Baseline, latest)
	// A reorder during the poll must preserve the unrelated target's observation.
	p.Sync([]Target{second, first}, false)
	release()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("poll did not complete")
	}
	if len(batch) != 1 || batch[0].DocID != second.DocID || !batch[0].Observed.Same(workspace.ReadDiskRevision(b)) {
		t.Fatalf("stale read must not replace a newer observation, got %+v", batch)
	}
	if repeated := p.PollNow(); len(repeated) != 0 {
		t.Fatalf("duplicated external update: %+v", repeated)
	}
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	if changed := p.PollNow(); len(changed) != 1 || changed[0].DocID != first.DocID || changed[0].Observed.Available() {
		t.Fatalf("next real change lost: %+v", changed)
	}
}

func TestPollerDiscardsReadFromPreviousTargetLifetime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.md")
	writeFileAtomic(t, path, []byte("base"))
	target := Target{DocID: 4, Path: path, Baseline: workspace.ReadDiskRevision(path)}
	for _, action := range []string{"remove-and-reopen", "explicitly-confirm-same-revision"} {
		t.Run(action, func(t *testing.T) {
			var p *Poller
			var once sync.Once
			p = NewPoller(Config{
				Interval: time.Hour,
				ReadRevision: func(name string) workspace.DiskRevision {
					rev := workspace.ReadDiskRevision(name)
					once.Do(func() {
						switch action {
						case "remove-and-reopen":
							p.Sync(nil, false)
							p.Sync([]Target{target}, false)
						default:
							p.RecordObserved(target.DocID, path, target.Baseline, target.Baseline)
						}
					})
					return rev
				},
			})
			t.Cleanup(p.Stop)
			p.Sync([]Target{target}, false)
			writeFileAtomic(t, path, []byte("changed while polling"))
			if changed := p.PollNow(); len(changed) != 0 {
				t.Fatalf("read from previous observation returned %+v", changed)
			}
			if actual := p.PollNow(); len(actual) != 1 || !actual[0].Observed.Same(workspace.ReadDiskRevision(path)) {
				t.Fatalf("fresh poll did not reconcile the file: %+v", actual)
			}
		})
	}
}

func TestPollerDuplicateTargetCannotKeepRemovedFileActive(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "one.md"), filepath.Join(dir, "two.md")
	writeFileAtomic(t, a, []byte("one"))
	writeFileAtomic(t, b, []byte("two"))
	first := Target{DocID: 8, Path: a, Baseline: workspace.ReadDiskRevision(a)}
	second := Target{DocID: 9, Path: b, Baseline: workspace.ReadDiskRevision(b)}
	p := NewPoller(Config{Interval: time.Hour})
	t.Cleanup(p.Stop)
	p.Sync([]Target{first, second}, false)
	writeFileAtomic(t, b, []byte("changed"))
	queued := p.PollNow()
	if len(queued) != 1 || !p.IsCurrent(queued[0]) {
		t.Fatal("missing initial observation")
	}
	p.Sync([]Target{first, first}, false)
	if n := p.Stats().ActiveTargets; n != 1 || p.IsCurrent(queued[0]) {
		t.Fatalf("removed file still active with %d targets", n)
	}
	writeFileAtomic(t, b, []byte("later change"))
	if changed := p.PollNow(); len(changed) > 0 {
		t.Fatalf("still polling removed file: %+v", changed)
	}
}
