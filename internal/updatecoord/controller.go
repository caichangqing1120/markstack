package updatecoord

import (
	"context"
	"sync"

	"markstack/internal/updater"
)

// Service is the updater surface coordinated by Controller.
type Service interface {
	Check(context.Context) (*updater.Offer, error)
	Prepare(context.Context, *updater.Offer, func(updater.Progress)) (*updater.Prepared, error)
}

// SourceSetter is implemented by services that switch download sources in place.
type SourceSetter interface {
	SetSource(string)
}

// Phase is the update panel's coordination phase.
type Phase uint8

const (
	Idle Phase = iota
	Checking
	Current
	Available
	Downloading
	Ready
	Canceled
	Failed
)

// State is an immutable UI-thread snapshot of the coordination state.
type State struct {
	Phase         Phase
	Err           error
	Offer         *updater.Offer
	Prepared      *updater.Prepared
	Progress      updater.Progress
	Automatic     bool
	Prompt        bool
	Cancel        context.CancelFunc
	RefreshCancel context.CancelFunc
	Downloading   bool
}

// Delivery carries the UI posting and invalidation callbacks for one operation.
type Delivery struct {
	Post       func(func()) bool
	Invalidate func()
}

// CheckOptions configures a Check operation.
type CheckOptions struct {
	Automatic  bool
	AutoUpdate bool
	Source     func() string
	Delivery   Delivery
}

// RefreshOptions configures a pending-offer refresh Check.
type RefreshOptions struct {
	AutoUpdate bool
	Source     func() string
	Delivery   Delivery
}

// DownloadOptions configures a Prepare operation.
type DownloadOptions struct {
	Automatic  bool
	AutoUpdate bool
	Source     string
	Delivery   Delivery
}

// Controller owns the update Check/Prepare coordination state machine:
// starting and canceling operations, classifying results, chaining automatic
// downloads and rejecting stale callbacks. UI posting, invalidation and
// rendering remain the shell's responsibility through Delivery and the Apply
// observer registered with Bind.
type Controller struct {
	mu            sync.Mutex
	closed        bool
	apply         func(State)
	busy          func() bool
	checkGen      uint64
	refreshGen    uint64
	downloadGen   uint64
	phase         Phase
	err           error
	offer         *updater.Offer
	prepared      *updater.Prepared
	progress      updater.Progress
	automatic     bool
	prompt        bool
	cancel        context.CancelFunc
	refreshCancel context.CancelFunc
	downloading   bool
	downloadDone  chan struct{}
}

// Bind registers the UI-thread state observer and external busy predicate.
func (c *Controller) Bind(apply func(State), busy func() bool) {
	c.mu.Lock()
	c.apply = apply
	c.busy = busy
	c.mu.Unlock()
}

// Snapshot returns the current coordination state.
func (c *Controller) Snapshot() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *Controller) snapshotLocked() State {
	return State{
		Phase: c.phase, Err: c.err, Offer: c.offer, Prepared: c.prepared, Progress: c.progress,
		Automatic: c.automatic, Prompt: c.prompt, Cancel: c.cancel, RefreshCancel: c.refreshCancel,
		Downloading: c.downloading,
	}
}

func (c *Controller) busyLocked() bool {
	if c.cancel != nil || c.downloading {
		return true
	}
	return c.busy != nil && c.busy()
}

func callInvalidate(delivery Delivery) {
	if delivery.Invalidate != nil {
		delivery.Invalidate()
	}
}

func resolveSource(source func() string) string {
	if source == nil {
		return ""
	}
	return source()
}
