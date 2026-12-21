package updatecoord

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"markstack/internal/updater"
)

type testService struct {
	mu          sync.Mutex
	check       func(context.Context) (*updater.Offer, error)
	prepare     func(context.Context, *updater.Offer, func(updater.Progress)) (*updater.Prepared, error)
	source      string
	sources     []string
	checkCount  int
	prepareDone int
}

func (s *testService) Check(ctx context.Context) (*updater.Offer, error) {
	s.mu.Lock()
	s.checkCount++
	fn := s.check
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return nil, nil
}

func (s *testService) Prepare(ctx context.Context, offer *updater.Offer, progress func(updater.Progress)) (*updater.Prepared, error) {
	s.mu.Lock()
	fn := s.prepare
	s.mu.Unlock()
	if fn != nil {
		prepared, err := fn(ctx, offer, progress)
		s.mu.Lock()
		s.prepareDone++
		s.mu.Unlock()
		return prepared, err
	}
	s.mu.Lock()
	s.prepareDone++
	s.mu.Unlock()
	return &updater.Prepared{}, nil
}

func (s *testService) SetSource(source string) {
	s.mu.Lock()
	s.source = source
	s.sources = append(s.sources, source)
	s.mu.Unlock()
}

func (s *testService) preparedCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prepareDone
}

func (s *testService) currentSource() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.source
}

type testUI struct {
	mu       sync.Mutex
	queue    []func()
	posts    int
	invalid  int
	applied  []State
	statesMu sync.Mutex
}

func (ui *testUI) post(fn func()) bool {
	ui.mu.Lock()
	ui.posts++
	ui.queue = append(ui.queue, fn)
	ui.mu.Unlock()
	return true
}

func (ui *testUI) postCount() int {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	return ui.posts
}

func (ui *testUI) invalidate() {
	ui.mu.Lock()
	ui.invalid++
	ui.mu.Unlock()
}

func (ui *testUI) apply(state State) {
	ui.statesMu.Lock()
	ui.applied = append(ui.applied, state)
	ui.statesMu.Unlock()
}

func (ui *testUI) run() {
	for {
		ui.mu.Lock()
		if len(ui.queue) == 0 {
			ui.mu.Unlock()
			return
		}
		fn := ui.queue[0]
		ui.queue = ui.queue[1:]
		ui.mu.Unlock()
		fn()
	}
}

func (ui *testUI) delivery() Delivery {
	return Delivery{Post: ui.post, Invalidate: ui.invalidate}
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for controller condition")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestControllerCancelAndFailure(t *testing.T) {
	t.Run("cancel-check", func(t *testing.T) {
		started := make(chan struct{})
		finished := make(chan struct{})
		service := &testService{check: func(ctx context.Context) (*updater.Offer, error) {
			close(started)
			<-ctx.Done()
			close(finished)
			return nil, ctx.Err()
		}}
		var controller Controller
		ui := &testUI{}
		controller.Bind(ui.apply, nil)
		if !controller.StartCheck(service, CheckOptions{Automatic: true, AutoUpdate: true, Source: func() string { return updater.SourceCNB }, Delivery: ui.delivery()}) {
			t.Fatal("StartCheck was rejected")
		}
		<-started
		state := controller.Snapshot()
		if state.Phase != Checking || state.Cancel == nil {
			t.Fatalf("checking state = %+v", state)
		}
		before := ui.postCount()
		state.Cancel()
		<-finished
		waitUntil(t, func() bool { return ui.postCount() > before })
		ui.run()
		final := controller.Snapshot()
		if final.Phase != Canceled || final.Cancel != nil || final.Prepared != nil || final.Offer != nil {
			t.Fatalf("canceled state = %+v", final)
		}
		if service.preparedCalls() != 0 {
			t.Fatal("canceled check started a download")
		}
	})

	t.Run("check-failure", func(t *testing.T) {
		boom := errors.New("check failed")
		done := make(chan struct{})
		service := &testService{check: func(ctx context.Context) (*updater.Offer, error) {
			defer close(done)
			return nil, boom
		}}
		var controller Controller
		ui := &testUI{}
		controller.Bind(ui.apply, nil)
		before := ui.postCount()
		controller.StartCheck(service, CheckOptions{Delivery: ui.delivery()})
		<-done
		waitUntil(t, func() bool { return ui.postCount() > before })
		ui.run()
		final := controller.Snapshot()
		if final.Phase != Failed || !errors.Is(final.Err, boom) || final.Cancel != nil {
			t.Fatalf("failed state = %+v", final)
		}
	})

	t.Run("cancel-download", func(t *testing.T) {
		offer := &updater.Offer{Version: "0.2.0"}
		service := &testService{check: func(context.Context) (*updater.Offer, error) { return offer, nil }}
		started := make(chan struct{})
		finished := make(chan struct{})
		service.prepare = func(ctx context.Context, _ *updater.Offer, progress func(updater.Progress)) (*updater.Prepared, error) {
			progress(updater.Progress{Done: 10, Total: 100, Source: updater.SourceCNB})
			close(started)
			<-ctx.Done()
			close(finished)
			return nil, ctx.Err()
		}
		var controller Controller
		ui := &testUI{}
		controller.Bind(ui.apply, nil)
		controller.StartCheck(service, CheckOptions{Delivery: ui.delivery()})
		waitUntil(t, func() bool {
			ui.run()
			return controller.Snapshot().Phase == Available
		})
		if !controller.StartDownload(service, DownloadOptions{Source: updater.SourceCNB, Delivery: ui.delivery()}) {
			t.Fatal("StartDownload was rejected")
		}
		<-started
		state := controller.Snapshot()
		if state.Cancel == nil || state.Phase != Downloading {
			t.Fatalf("downloading state = %+v", state)
		}
		before := ui.postCount()
		state.Cancel()
		<-finished
		waitUntil(t, func() bool { return ui.postCount() > before })
		ui.run()
		final := controller.Snapshot()
		if final.Phase != Canceled || final.Prepared != nil || final.Prompt || final.Cancel != nil {
			t.Fatalf("canceled download state = %+v", final)
		}
	})
}

func TestControllerAutomaticDownload(t *testing.T) {
	offer := &updater.Offer{Version: "0.2.0"}
	service := &testService{check: func(context.Context) (*updater.Offer, error) { return offer, nil }}
	service.prepare = func(ctx context.Context, _ *updater.Offer, progress func(updater.Progress)) (*updater.Prepared, error) {
		progress(updater.Progress{Done: 50, Total: 100, Delta: true, Source: updater.SourceCNB})
		return &updater.Prepared{SourceUsed: updater.SourceCNB}, nil
	}
	var controller Controller
	ui := &testUI{}
	controller.Bind(ui.apply, nil)
	if !controller.StartCheck(service, CheckOptions{
		Automatic: true, AutoUpdate: true, Source: func() string { return updater.SourceCNB }, Delivery: ui.delivery(),
	}) {
		t.Fatal("StartCheck was rejected")
	}
	waitUntil(t, func() bool {
		ui.run()
		return controller.Snapshot().Phase == Ready
	})
	final := controller.Snapshot()
	if final.Offer != offer || final.Prepared == nil || !final.Prompt || !final.Automatic {
		t.Fatalf("ready state = %+v", final)
	}
	if final.Progress.Done != 50 || final.Progress.Total != 100 {
		t.Fatalf("progress = %+v", final.Progress)
	}
	if service.currentSource() != updater.SourceCNB {
		t.Fatalf("prepare source = %q", service.currentSource())
	}
	if service.preparedCalls() != 1 {
		t.Fatalf("prepare calls = %d", service.preparedCalls())
	}
}

func TestControllerStaleCallbacks(t *testing.T) {
	t.Run("stale-check-after-reset", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		done := make(chan struct{})
		service := &testService{check: func(context.Context) (*updater.Offer, error) {
			close(started)
			<-release
			close(done)
			return &updater.Offer{Version: "0.2.0"}, nil
		}}
		var controller Controller
		ui := &testUI{}
		controller.Bind(ui.apply, nil)
		controller.StartCheck(service, CheckOptions{Automatic: true, AutoUpdate: true, Source: func() string { return updater.SourceCNB }, Delivery: ui.delivery()})
		<-started
		controller.Reset()
		ui.run()
		before := ui.postCount()
		close(release)
		<-done
		waitUntil(t, func() bool { return ui.postCount() > before })
		ui.run()
		final := controller.Snapshot()
		if final.Phase != Idle || final.Offer != nil || final.Prepared != nil || service.preparedCalls() != 0 {
			t.Fatalf("stale check applied: %+v prepared=%d", final, service.preparedCalls())
		}
	})

	t.Run("stale-download-after-reset", func(t *testing.T) {
		offer := &updater.Offer{Version: "0.2.0"}
		service := &testService{check: func(context.Context) (*updater.Offer, error) { return offer, nil }}
		started := make(chan struct{})
		release := make(chan struct{})
		done := make(chan struct{})
		service.prepare = func(context.Context, *updater.Offer, func(updater.Progress)) (*updater.Prepared, error) {
			close(started)
			<-release
			close(done)
			return &updater.Prepared{}, nil
		}
		var controller Controller
		ui := &testUI{}
		controller.Bind(ui.apply, nil)
		controller.StartCheck(service, CheckOptions{Delivery: ui.delivery()})
		waitUntil(t, func() bool {
			ui.run()
			return controller.Snapshot().Phase == Available
		})
		if !controller.StartDownload(service, DownloadOptions{Source: updater.SourceCNB, Delivery: ui.delivery()}) {
			t.Fatal("StartDownload was rejected")
		}
		<-started
		controller.Reset()
		ui.run()
		before := ui.postCount()
		close(release)
		<-done
		waitUntil(t, func() bool { return ui.postCount() > before })
		ui.run()
		final := controller.Snapshot()
		if final.Phase != Idle || final.Prepared != nil || final.Prompt {
			t.Fatalf("stale download applied: %+v", final)
		}
	})

	t.Run("stale-refresh-after-reset", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		done := make(chan struct{})
		service := &testService{check: func(context.Context) (*updater.Offer, error) {
			close(started)
			<-release
			close(done)
			return &updater.Offer{Version: "0.3.0"}, nil
		}}
		var controller Controller
		ui := &testUI{}
		controller.Bind(ui.apply, nil)
		controller.RefreshPending(service, RefreshOptions{AutoUpdate: true, Source: func() string { return updater.SourceCNB }, Delivery: ui.delivery()})
		<-started
		controller.Reset()
		ui.run()
		before := ui.postCount()
		close(release)
		<-done
		waitUntil(t, func() bool { return ui.postCount() > before })
		ui.run()
		final := controller.Snapshot()
		if final.Phase != Idle || final.Offer != nil || final.Prepared != nil || service.preparedCalls() != 0 {
			t.Fatalf("stale refresh applied: %+v prepared=%d", final, service.preparedCalls())
		}
	})
}

func TestControllerConcurrentCallbacksAreRaceFree(t *testing.T) {
	service := &testService{check: func(context.Context) (*updater.Offer, error) {
		return &updater.Offer{Version: "0.2.0"}, nil
	}}
	service.prepare = func(ctx context.Context, _ *updater.Offer, progress func(updater.Progress)) (*updater.Prepared, error) {
		progress(updater.Progress{Done: 25, Total: 100, Source: updater.SourceCNB})
		return &updater.Prepared{}, nil
	}
	var controller Controller
	var appliedMu sync.Mutex
	applied := 0
	controller.Bind(func(State) {
		appliedMu.Lock()
		applied++
		appliedMu.Unlock()
	}, nil)
	delivery := Delivery{Post: func(fn func()) bool { go fn(); return true }}
	for range 20 {
		controller.StartCheck(service, CheckOptions{Automatic: true, AutoUpdate: true, Source: func() string { return updater.SourceCNB }, Delivery: delivery})
		state := controller.Snapshot()
		if state.Cancel != nil {
			state.Cancel()
		}
		controller.StopAutomatic()
		controller.Reset()
		controller.Snapshot()
	}
	controller.Close(false)
	appliedMu.Lock()
	defer appliedMu.Unlock()
	if applied == 0 {
		t.Fatal("apply observer was never called")
	}
}
