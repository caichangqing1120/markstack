package recoverycoord

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testSnapshot struct {
	Version int
	Bodies  []string
}

type testProvider struct {
	root   string
	active int
	drafts []DraftSignature[int]
}

func (p *testProvider) Root() string  { return p.root }
func (p *testProvider) TabCount() int { return len(p.drafts) }
func (p *testProvider) TabDirtyAt(index int) (DraftSignature[int], bool, bool) {
	d := p.drafts[index]
	return d, d.ID == p.active, true
}

func (p *testProvider) buildSnapshot() testSnapshot {
	bodies := make([]string, len(p.drafts))
	for i, d := range p.drafts {
		bodies[i] = d.Body
	}
	return testSnapshot{Version: 1, Bodies: bodies}
}

func TestSnapshotWriterCoalescesBurstAndDebounce(t *testing.T) {
	var mu sync.Mutex
	var writes []string
	var wakes atomic.Int32
	done := make(chan struct{}, 1)

	writer := NewSnapshotWriter(func(s testSnapshot) error {
		mu.Lock()
		writes = append(writes, strings.Join(s.Bodies, ","))
		mu.Unlock()
		select {
		case done <- struct{}{}:
		default:
		}
		return nil
	}, func() {
		wakes.Add(1)
	}, WithDebounce(15*time.Millisecond))
	defer writer.Close()

	for _, body := range []string{"one", "two", "latest"} {
		writer.Schedule(testSnapshot{Version: 1, Bodies: []string{body}})
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("debounced snapshot did not write")
	}
	if err := writer.Flush(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(writes) == 0 || writes[len(writes)-1] != "latest" {
		t.Fatalf("writes=%q", writes)
	}
	if wakes.Load() == 0 {
		t.Fatal("expected onWake callback")
	}
	if writer.Pending() {
		t.Fatal("writer still reports Pending after Flush")
	}
	if err, ok := writer.CurrentResult(); !ok || err != nil {
		t.Fatalf("CurrentResult=(%v, %v), want (nil, true)", err, ok)
	}
}

func TestSnapshotWriterNeverFinishesWithOlderBlockedWrite(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	var writes []string

	writer := NewSnapshotWriter(func(s testSnapshot) error {
		body := s.Bodies[0]
		if body == "first" {
			close(started)
			<-release
		}
		mu.Lock()
		writes = append(writes, body)
		mu.Unlock()
		return nil
	}, nil)
	defer writer.Close()

	writer.Schedule(testSnapshot{Version: 1, Bodies: []string{"first"}})
	firstFlush := make(chan error, 1)
	go func() { firstFlush <- writer.Flush() }()
	<-started

	writer.Schedule(testSnapshot{Version: 1, Bodies: []string{"middle"}})
	writer.Schedule(testSnapshot{Version: 1, Bodies: []string{"latest"}})
	close(release)

	if err := <-firstFlush; err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(writes) < 2 || writes[len(writes)-1] != "latest" {
		t.Fatalf("writes=%q", writes)
	}
}

func TestSnapshotWriterRetriesAfterFailureAndCloseIsIdempotent(t *testing.T) {
	var attempts atomic.Int32
	var saved string
	writer := NewSnapshotWriter(func(s testSnapshot) error {
		if attempts.Add(1) == 1 {
			return errors.New("disk full")
		}
		saved = s.Bodies[0]
		return nil
	}, nil)

	rev := writer.Schedule(testSnapshot{Version: 1, Bodies: []string{"draft"}})
	if rev != 1 || writer.Revision() != 1 || writer.RevisionCounter().Load() != 1 {
		t.Fatalf("rev=%d counter=%d", rev, writer.Revision())
	}
	if err := writer.Flush(); err == nil {
		t.Fatal("expected initial write error")
	}
	if err := writer.Flush(); err != nil || attempts.Load() != 2 || saved != "draft" {
		t.Fatalf("retry err=%v attempts=%d saved=%q", err, attempts.Load(), saved)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("second Close=%v", err)
	}
	if err := writer.Flush(); err != nil {
		t.Fatalf("post-close Flush=%v", err)
	}
	if rev := writer.Schedule(testSnapshot{Version: 1, Bodies: []string{"after"}}); rev != 0 {
		t.Fatalf("post-close Schedule rev=%d, want 0", rev)
	}
}

func TestSnapshotWriterConcurrentErrorDrainRace(t *testing.T) {
	writer := NewSnapshotWriter(func(testSnapshot) error {
		return errors.New("io error")
	}, nil, WithDebounce(5*time.Millisecond))

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-writer.Errors():
				_, _ = writer.CurrentResult()
				_ = writer.Pending()
				runtime.Gosched()
			case <-stop:
				return
			}
		}
	}()

	for i := 0; i < 500; i++ {
		writer.Schedule(testSnapshot{Version: 1, Bodies: []string{"x"}})
		_ = writer.Flush()
	}
	close(stop)
	wg.Wait()
	if err := writer.Close(); err == nil {
		t.Fatal("expected failing writer Close to return error")
	}
}

func TestCheckStateMatchesZeroAllocsAndDetectsChanges(t *testing.T) {
	provider := &testProvider{
		root:   "/work",
		active: 2,
		drafts: []DraftSignature[int]{
			{ID: 1, Path: "/work/a.md", Title: "a.md", Body: "hello", Saved: "h", Newline: "\n", EncodingHistory: 10, SourceAvailable: true},
			{ID: 2, Path: "/work/b.md", Title: "b.md", Body: "world", Saved: "w", Newline: "\r\n", BOM: true, Encoding: 2, EncodingExplicit: true, EncodingHistory: 20},
		},
	}

	var check CheckState[int]
	if check.Matches(provider, false) {
		t.Fatal("uninitialized check should not match")
	}
	check.Update(provider, false)
	if !check.Matches(provider, false) {
		t.Fatal("updated check should match identical provider")
	}

	// Steady-state Matches should perform zero heap allocations.
	allocs := testing.AllocsPerRun(50, func() {
		if !check.Matches(provider, false) {
			t.Fatal("expected match")
		}
	})
	if allocs != 0 {
		t.Fatalf("CheckState.Matches allocs=%v, want 0", allocs)
	}

	// Mutating any signature field invalidates match.
	provider.drafts[1].EncodingHistory = 21
	if check.Matches(provider, false) {
		t.Fatal("EncodingHistory change was missed")
	}
	provider.drafts[1].EncodingHistory = 20

	provider.root = "/other"
	if check.Matches(provider, false) {
		t.Fatal("root change was missed")
	}
	provider.root = "/work"

	// Active tab falling back to first dirty tab when active is clean.
	provider.active = 999
	if check.Matches(provider, false) {
		t.Fatal("active tab change was missed")
	}
	check.Update(provider, false)
	if check.activeID != 1 {
		t.Fatalf("fallback activeID=%d, want 1", check.activeID)
	}

	// Discarded state transition.
	if check.Matches(provider, true) {
		t.Fatal("discard transition was missed")
	}
	check.Update(provider, true)
	if !check.Matches(provider, true) || len(check.drafts) != 0 {
		t.Fatalf("discarded check did not clear drafts: len=%d", len(check.drafts))
	}
}

func TestCoordinatorThrottleSignatureDiscardAndStop(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var saved []testSnapshot

	var coord Coordinator[testSnapshot, int]
	coord.SetClock(func() time.Time { return now })
	coord.SetLargeDocPolicy(16, time.Second)
	empty := testSnapshot{Version: 1}
	coord.Start(empty, func(s testSnapshot) error {
		mu.Lock()
		saved = append(saved, s)
		mu.Unlock()
		return nil
	}, nil, WithDebounce(5*time.Millisecond))

	provider := &testProvider{
		root:   "/work",
		active: 1,
		drafts: []DraftSignature[int]{{ID: 1, Body: "0123456789abcdef"}}, // 16 bytes -> large
	}

	// First schedule succeeds and arms throttle.
	if !coord.Schedule(provider, provider.buildSnapshot, empty) {
		t.Fatal("first schedule should succeed")
	}
	// Identical state is skipped.
	if coord.Schedule(provider, provider.buildSnapshot, empty) {
		t.Fatal("duplicate state should be skipped")
	}
	// Mutate within throttle window -> throttled.
	provider.drafts[0].Body = "0123456789abcdef-v2"
	now = now.Add(500 * time.Millisecond)
	if coord.Schedule(provider, provider.buildSnapshot, empty) {
		t.Fatal("large dirty edit within throttle window should be deferred")
	}
	// Advance clock past throttle -> scheduled.
	now = now.Add(600 * time.Millisecond)
	if !coord.Schedule(provider, provider.buildSnapshot, empty) {
		t.Fatal("edit after throttle window should be scheduled")
	}
	// Flush immediately bypasses throttle even if modified 1ms later.
	provider.drafts[0].Body = "0123456789abcdef-v3"
	now = now.Add(time.Millisecond)
	if err := coord.Flush(provider, provider.buildSnapshot, empty); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	last := saved[len(saved)-1]
	mu.Unlock()
	if len(last.Bodies) != 1 || last.Bodies[0] != "0123456789abcdef-v3" {
		t.Fatalf("flushed snapshot=%+v", last)
	}

	// Discard cleanup via Stop writes empty snapshot and detaches writer.
	coord.SetDiscarded(true)
	if err := coord.Stop(provider, provider.buildSnapshot, empty); err != nil {
		t.Fatal(err)
	}
	if coord.Active() {
		t.Fatal("Stop did not detach writer")
	}
	mu.Lock()
	finalSnap := saved[len(saved)-1]
	mu.Unlock()
	if len(finalSnap.Bodies) != 0 {
		t.Fatalf("discarded Stop wrote drafts: %+v", finalSnap)
	}
}

func TestCoordinatorRetryAndDrainErrors(t *testing.T) {
	empty := testSnapshot{Version: 1}
	provider := &testProvider{
		root:   "/work",
		active: 1,
		drafts: []DraftSignature[int]{{ID: 1, Body: "draft-1"}},
	}

	var coord Coordinator[testSnapshot, int]
	if err := coord.Retry(provider, provider.buildSnapshot, empty, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("inactive Retry=%v, want ErrUnavailable", err)
	}
	loadErr := errors.New("corrupt journal")
	coord.SetLoadErr(loadErr)
	if err := coord.Retry(provider, provider.buildSnapshot, empty, nil); !errors.Is(err, loadErr) {
		t.Fatalf("loadErr Retry=%v, want %v", err, loadErr)
	}
	coord.SetLoadErr(nil)

	var attempts atomic.Int32
	releaseSecond := make(chan struct{})
	secondStarted := make(chan struct{})
	coord.Start(empty, func(s testSnapshot) error {
		n := attempts.Add(1)
		if n == 1 {
			return errors.New("disk unavailable")
		}
		if n == 2 {
			close(secondStarted)
			<-releaseSecond
		}
		return nil
	}, nil, WithDebounce(5*time.Millisecond))
	defer coord.Stop(provider, provider.buildSnapshot, empty)

	if err := coord.Flush(provider, provider.buildSnapshot, empty); err == nil {
		t.Fatal("expected initial failure")
	}
	coord.DrainErrors()
	if coord.WriteErr() == nil {
		t.Fatal("expected WriteErr after failed flush")
	}

	woke := false
	if err := coord.Retry(provider, provider.buildSnapshot, empty, func() { woke = true }); err != nil {
		t.Fatal(err)
	}
	if !woke || !coord.Pending() {
		t.Fatalf("woke=%v pending=%v", woke, coord.Pending())
	}
	<-secondStarted
	// Old failure must remain visible while retry is still in flight.
	coord.DrainErrors()
	if coord.WriteErr() == nil {
		t.Fatal("WriteErr cleared before latest retry completed")
	}
	close(releaseSecond)
	if err := coord.Writer().Flush(); err != nil {
		t.Fatal(err)
	}
	coord.DrainErrors()
	if coord.WriteErr() != nil || coord.Pending() {
		t.Fatalf("WriteErr=%v Pending=%v after successful retry", coord.WriteErr(), coord.Pending())
	}
}

func TestCoordinatorResolveStorePathAndStateBridge(t *testing.T) {
	var coord Coordinator[testSnapshot, int]
	rel := filepath.Join("sub", "recovery.json")
	got, err := coord.ResolveStorePath(rel, true)
	if err != nil || got != rel || coord.BasePath() != "" {
		t.Fatalf("detached ResolveStorePath=(%q, %v) base=%q", got, err, coord.BasePath())
	}
	got, err = coord.ResolveStorePath(rel, false)
	if err != nil || !filepath.IsAbs(got) || coord.BasePath() != got {
		t.Fatalf("primary ResolveStorePath=(%q, %v) base=%q", got, err, coord.BasePath())
	}

	coord.JoinLoadErr(errors.New("a"))
	coord.JoinLoadErr(errors.New("b"))
	st := coord.ExportState()
	roundTrip := CoordinatorFromState(st)
	if roundTrip.BasePath() != got || roundTrip.LoadErr() == nil {
		t.Fatalf("roundTrip base=%q loadErr=%v", roundTrip.BasePath(), roundTrip.LoadErr())
	}
}
