// Package recoverycoord provides pure-Go crash-recovery snapshot scheduling,
// coalescing async persistence, dirty-draft signature deduplication, throttling,
// retry, and shutdown coordination without any GUI or UI toolkit dependencies.
package recoverycoord

import (
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultDebounce is the default coalescing window for SnapshotWriter.
	DefaultDebounce = 250 * time.Millisecond
	// DefaultLargeDocThreshold is the dirty document byte size above which
	// recovery snapshot scheduling is throttled.
	DefaultLargeDocThreshold = 256 << 10
	// DefaultLargeDocThrottle is the minimum interval between scheduled
	// snapshots while a large dirty document is present.
	DefaultLargeDocThrottle = time.Second
)

var (
	// ErrUnavailable is returned when retry is requested without an active writer
	// and no prior load error was recorded.
	ErrUnavailable = errors.New("draft backup is unavailable")
	// ErrWriterClosed is returned when scheduling against a closed writer.
	ErrWriterClosed = errors.New("draft backup writer is closed")
)

// WriterOption configures a SnapshotWriter.
type WriterOption func(*writerConfig)

type writerConfig struct {
	debounce time.Duration
}

// WithDebounce overrides the default 250ms coalescing debounce window.
func WithDebounce(d time.Duration) WriterOption {
	return func(cfg *writerConfig) {
		if d > 0 {
			cfg.debounce = d
		}
	}
}

type snapshotRequest[Snapshot any] struct {
	value    Snapshot
	revision uint64
}

type snapshotResult struct {
	revision uint64
	err      error
}

// SnapshotWriter coalesces scheduled snapshots on a background goroutine and
// tracks the latest revision/result without blocking callers.
type SnapshotWriter[Snapshot any] struct {
	save     func(Snapshot) error
	onWake   func()
	debounce time.Duration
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

// NewSnapshotWriter starts a background coalescing writer that invokes save for
// the latest scheduled snapshot and calls onWake (if non-nil) after each write.
func NewSnapshotWriter[Snapshot any](save func(Snapshot) error, onWake func(), opts ...WriterOption) *SnapshotWriter[Snapshot] {
	cfg := writerConfig{debounce: DefaultDebounce}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	writer := &SnapshotWriter[Snapshot]{
		save:     save,
		onWake:   onWake,
		debounce: cfg.debounce,
		queue:    make(chan snapshotRequest[Snapshot], 1),
		flush:    make(chan chan error),
		stop:     make(chan chan error),
		errors:   make(chan error, 1),
		done:     make(chan struct{}),
	}
	go writer.run()
	return writer
}

// Schedule enqueues snapshot, replacing any older unstarted queued snapshot.
// Returns the monotonically increasing revision number, or 0 if closed.
func (writer *SnapshotWriter[Snapshot]) Schedule(snapshot Snapshot) uint64 {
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
func (writer *SnapshotWriter[Snapshot]) CurrentResult() (error, bool) {
	result := writer.result.Load()
	if result == nil || result.revision != writer.revision.Load() {
		return nil, false
	}
	return result.err, true
}

// Pending reports whether at least one snapshot has been scheduled and the
// latest scheduled revision has not yet completed writing.
func (writer *SnapshotWriter[Snapshot]) Pending() bool {
	_, completed := writer.CurrentResult()
	return writer.revision.Load() != 0 && !completed
}

// Revision returns the latest scheduled revision counter.
func (writer *SnapshotWriter[Snapshot]) Revision() uint64 {
	return writer.revision.Load()
}

// RevisionCounter exposes the underlying atomic revision counter for callers
// that inspect live revision updates.
func (writer *SnapshotWriter[Snapshot]) RevisionCounter() *atomic.Uint64 {
	return &writer.revision
}

// Errors returns the buffered notification channel signaled after each write.
func (writer *SnapshotWriter[Snapshot]) Errors() chan error {
	return writer.errors
}

// Done returns a channel that is closed once the writer has finished shutting down.
func (writer *SnapshotWriter[Snapshot]) Done() <-chan struct{} {
	return writer.done
}

// Flush immediately persists any pending snapshot and blocks until completion.
func (writer *SnapshotWriter[Snapshot]) Flush() error {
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

// Close flushes any pending snapshot and stops the background writer goroutine.
// Repeated calls are idempotent and return the original shutdown error.
func (writer *SnapshotWriter[Snapshot]) Close() error {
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

func (writer *SnapshotWriter[Snapshot]) run() {
	var latest snapshotRequest[Snapshot]
	var pending bool
	var timer *time.Timer
	var tick <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			tick = nil
		}
	}
	defer stopTimer()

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
			if writer.onWake != nil {
				writer.onWake()
			}
			drain()
			if latest.revision == attempt.revision {
				return err
			}
		}
	}
	for {
		select {
		case latest = <-writer.queue:
			pending = true
			if timer == nil {
				timer = time.NewTimer(writer.debounce)
			} else {
				timer.Reset(writer.debounce)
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

// DraftSignature captures the dirty-document identity fields needed to detect
// whether a recovery snapshot needs to be rebuilt and scheduled.
type DraftSignature[History comparable] struct {
	ID                       int
	Path                     string
	Title                    string
	Body                     string
	Saved                    string
	Newline                  string
	Location                 string
	BOM                      bool
	Conflict                 bool
	Encoding                 uint8
	EncodingExplicit         bool
	EncodingHistory          History
	SourceAvailable          bool
	PendingStart, PendingEnd int
	PendingText              string
}

// DraftProvider supplies the session root and indexed access to tabs without
// coupling recoverycoord to session or UI types, enabling zero-allocation checks.
type DraftProvider[History comparable] interface {
	Root() string
	TabCount() int
	TabDirtyAt(index int) (sig DraftSignature[History], isActive bool, dirty bool)
}

// CheckState caches the last inspected set of dirty draft signatures so steady
// frames can skip snapshot construction with zero allocations.
type CheckState[History comparable] struct {
	initialized bool
	discarded   bool
	root        string
	activeID    int
	drafts      []DraftSignature[History]
}

// Matches reports whether the provider's current dirty drafts and discard state
// exactly match the cached signature state.
func (check *CheckState[History]) Matches(provider DraftProvider[History], discarded bool) bool {
	if !check.initialized || check.discarded != discarded {
		return false
	}
	if discarded {
		return len(check.drafts) == 0
	}
	if provider == nil || check.root != provider.Root() {
		return false
	}
	activeID := 0
	dirtyIndex := 0
	count := provider.TabCount()
	for i := 0; i < count; i++ {
		sig, isActive, dirty := provider.TabDirtyAt(i)
		if !dirty {
			continue
		}
		if dirtyIndex >= len(check.drafts) || check.drafts[dirtyIndex] != sig {
			return false
		}
		dirtyIndex++
		if isActive {
			activeID = sig.ID
		}
	}
	if dirtyIndex != len(check.drafts) {
		return false
	}
	if activeID == 0 && len(check.drafts) > 0 {
		activeID = check.drafts[0].ID
	}
	return check.activeID == activeID
}

// Update snapshots the provider's current dirty drafts into check, reusing the
// existing backing slice capacity.
func (check *CheckState[History]) Update(provider DraftProvider[History], discarded bool) {
	check.initialized = true
	check.discarded = discarded
	check.drafts = check.drafts[:0]
	check.activeID = 0
	if provider != nil {
		check.root = provider.Root()
	} else {
		check.root = ""
	}
	if discarded || provider == nil {
		return
	}
	count := provider.TabCount()
	for i := 0; i < count; i++ {
		sig, isActive, dirty := provider.TabDirtyAt(i)
		if !dirty {
			continue
		}
		check.drafts = append(check.drafts, sig)
		if isActive {
			check.activeID = sig.ID
		}
	}
	if check.activeID == 0 && len(check.drafts) > 0 {
		check.activeID = check.drafts[0].ID
	}
}

// HasLargeDirty reports whether any dirty draft's committed body length meets
// or exceeds threshold bytes.
func HasLargeDirty[History comparable](provider DraftProvider[History], threshold int) bool {
	if provider == nil {
		return false
	}
	if threshold <= 0 {
		threshold = DefaultLargeDocThreshold
	}
	count := provider.TabCount()
	for i := 0; i < count; i++ {
		sig, _, dirty := provider.TabDirtyAt(i)
		if dirty && len(sig.Body) >= threshold {
			return true
		}
	}
	return false
}

// State holds the complete serializable/bridgeable coordinator state for
// callers transitioning from flattened subsystem fields.
type State[Snapshot any, History comparable] struct {
	Writer            *SnapshotWriter[Snapshot]
	BasePath          string
	LoadErr           error
	WriteErr          error
	Last              Snapshot
	Check             CheckState[History]
	ThrottledUntil    time.Time
	Discarded         bool
	LargeDocThreshold int
	LargeDocThrottle  time.Duration
	Now               func() time.Time
}

// Coordinator owns recovery writer lifecycle, throttling, signature matching,
// discard/cleanup coordination, retry scheduling, and async error draining.
// Its zero value is ready to use.
type Coordinator[Snapshot any, History comparable] struct {
	writer            *SnapshotWriter[Snapshot]
	basePath          string
	loadErr           error
	writeErr          error
	last              Snapshot
	check             CheckState[History]
	throttledUntil    time.Time
	discarded         bool
	largeDocThreshold int
	largeDocThrottle  time.Duration
	nowFn             func() time.Time
}

// CoordinatorFromState constructs a Coordinator initialized from state.
func CoordinatorFromState[Snapshot any, History comparable](st State[Snapshot, History]) Coordinator[Snapshot, History] {
	return Coordinator[Snapshot, History]{
		writer:            st.Writer,
		basePath:          st.BasePath,
		loadErr:           st.LoadErr,
		writeErr:          st.WriteErr,
		last:              st.Last,
		check:             st.Check,
		throttledUntil:    st.ThrottledUntil,
		discarded:         st.Discarded,
		largeDocThreshold: st.LargeDocThreshold,
		largeDocThrottle:  st.LargeDocThrottle,
		nowFn:             st.Now,
	}
}

// ExportState returns the current Coordinator state.
func (c *Coordinator[Snapshot, History]) ExportState() State[Snapshot, History] {
	return State[Snapshot, History]{
		Writer:            c.writer,
		BasePath:          c.basePath,
		LoadErr:           c.loadErr,
		WriteErr:          c.writeErr,
		Last:              c.last,
		Check:             c.check,
		ThrottledUntil:    c.throttledUntil,
		Discarded:         c.discarded,
		LargeDocThreshold: c.largeDocThreshold,
		LargeDocThrottle:  c.largeDocThrottle,
		Now:               c.nowFn,
	}
}

func (c *Coordinator[Snapshot, History]) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *Coordinator[Snapshot, History]) threshold() int {
	if c.largeDocThreshold > 0 {
		return c.largeDocThreshold
	}
	return DefaultLargeDocThreshold
}

func (c *Coordinator[Snapshot, History]) throttleDuration() time.Duration {
	if c.largeDocThrottle > 0 {
		return c.largeDocThrottle
	}
	return DefaultLargeDocThrottle
}

// SetClock overrides the clock used for large-document throttling (primarily for tests).
func (c *Coordinator[Snapshot, History]) SetClock(now func() time.Time) {
	c.nowFn = now
}

// SetLargeDocPolicy configures the byte threshold and throttle window for large dirty documents.
func (c *Coordinator[Snapshot, History]) SetLargeDocPolicy(threshold int, throttle time.Duration) {
	c.largeDocThreshold = threshold
	c.largeDocThrottle = throttle
}

// ResolveStorePath normalizes non-detached primary store paths to absolute paths
// and records BasePath for detached window recovery discovery.
func (c *Coordinator[Snapshot, History]) ResolveStorePath(path string, detached bool) (string, error) {
	if detached || path == "" {
		return path, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	c.basePath = abs
	return abs, nil
}

// BasePath returns the recorded primary recovery journal path.
func (c *Coordinator[Snapshot, History]) BasePath() string { return c.basePath }

// SetBasePath updates the recorded primary recovery journal path.
func (c *Coordinator[Snapshot, History]) SetBasePath(path string) { c.basePath = path }

// LoadErr returns the startup/load recovery error, if any.
func (c *Coordinator[Snapshot, History]) LoadErr() error { return c.loadErr }

// SetLoadErr records a recovery startup/load error.
func (c *Coordinator[Snapshot, History]) SetLoadErr(err error) { c.loadErr = err }

// JoinLoadErr appends err to the recorded recovery startup/load error.
func (c *Coordinator[Snapshot, History]) JoinLoadErr(err error) {
	c.loadErr = errors.Join(c.loadErr, err)
}

// WriteErr returns the latest durable write error drained from the writer.
func (c *Coordinator[Snapshot, History]) WriteErr() error { return c.writeErr }

// SetWriteErr records a write error explicitly.
func (c *Coordinator[Snapshot, History]) SetWriteErr(err error) { c.writeErr = err }

// Last returns the most recently accepted recovery snapshot.
func (c *Coordinator[Snapshot, History]) Last() Snapshot { return c.last }

// SetLast sets the baseline recovery snapshot.
func (c *Coordinator[Snapshot, History]) SetLast(snapshot Snapshot) { c.last = snapshot }

// Discarded reports whether the user explicitly discarded drafts on quit.
func (c *Coordinator[Snapshot, History]) Discarded() bool { return c.discarded }

// SetDiscarded updates whether drafts are discarded (causing empty-snapshot cleanup).
func (c *Coordinator[Snapshot, History]) SetDiscarded(discarded bool) { c.discarded = discarded }

// Active reports whether a recovery writer is currently attached.
func (c *Coordinator[Snapshot, History]) Active() bool { return c.writer != nil }

// Pending reports whether the attached recovery writer has an uncompleted write.
func (c *Coordinator[Snapshot, History]) Pending() bool {
	return c.writer != nil && c.writer.Pending()
}

// Writer returns the attached SnapshotWriter, or nil if recovery is disabled.
func (c *Coordinator[Snapshot, History]) Writer() *SnapshotWriter[Snapshot] { return c.writer }

// SetWriter replaces the attached SnapshotWriter (e.g., for testing or custom wiring).
func (c *Coordinator[Snapshot, History]) SetWriter(writer *SnapshotWriter[Snapshot]) {
	c.writer = writer
}

// Start records the initial snapshot baseline and starts a new background writer.
func (c *Coordinator[Snapshot, History]) Start(initial Snapshot, save func(Snapshot) error, onWake func(), opts ...WriterOption) {
	c.last = initial
	c.writer = NewSnapshotWriter(save, onWake, opts...)
}

// Schedule evaluates throttling, draft-signature deduplication, and snapshot
// equality, scheduling a background write only when committed recovery state changed.
// Returns true if a new snapshot was enqueued.
func (c *Coordinator[Snapshot, History]) Schedule(provider DraftProvider[History], build func() Snapshot, empty Snapshot) bool {
	if c.writer == nil {
		return false
	}
	if !c.throttledUntil.IsZero() && c.now().Before(c.throttledUntil) && HasLargeDirty(provider, c.threshold()) {
		return false
	}
	if c.check.Matches(provider, c.discarded) {
		return false
	}
	c.check.Update(provider, c.discarded)
	snapshot := empty
	if !c.discarded && build != nil {
		snapshot = build()
	}
	if reflect.DeepEqual(snapshot, c.last) {
		return false
	}
	c.last = snapshot
	if HasLargeDirty(provider, c.threshold()) {
		c.throttledUntil = c.now().Add(c.throttleDuration())
	} else {
		c.throttledUntil = time.Time{}
	}
	c.writer.Schedule(snapshot)
	return true
}

// Flush clears any large-document throttle, schedules the latest snapshot if
// changed, and blocks until the writer finishes persisting it.
func (c *Coordinator[Snapshot, History]) Flush(provider DraftProvider[History], build func() Snapshot, empty Snapshot) error {
	if c.writer == nil {
		return nil
	}
	c.throttledUntil = time.Time{}
	c.Schedule(provider, build, empty)
	return c.writer.Flush()
}

// Retry queues the current committed drafts even if their text did not change
// since a failed attempt. It never flushes synchronously on the caller thread.
func (c *Coordinator[Snapshot, History]) Retry(provider DraftProvider[History], build func() Snapshot, empty Snapshot, onWake func()) error {
	if c.writer == nil {
		if c.loadErr != nil {
			return c.loadErr
		}
		return ErrUnavailable
	}
	snapshot := empty
	if !c.discarded && build != nil {
		snapshot = build()
	}
	if c.writer.Schedule(snapshot) == 0 {
		return ErrWriterClosed
	}
	c.last = snapshot
	c.check.Update(provider, c.discarded)
	c.throttledUntil = time.Time{}
	if onWake != nil {
		onWake()
	}
	return nil
}

// Stop clears throttling, schedules any final snapshot (including discard
// cleanup), closes the writer, and detaches it.
func (c *Coordinator[Snapshot, History]) Stop(provider DraftProvider[History], build func() Snapshot, empty Snapshot) error {
	if c.writer == nil {
		return nil
	}
	c.throttledUntil = time.Time{}
	c.Schedule(provider, build, empty)
	err := c.writer.Close()
	c.writer = nil
	return err
}

// DrainErrors consumes queued writer completion notifications and updates
// WriteErr only when a result matches the latest scheduled revision.
func (c *Coordinator[Snapshot, History]) DrainErrors() {
	if c.writer == nil {
		return
	}
	errorsCh := c.writer.Errors()
	for {
		select {
		case <-errorsCh:
			if err, current := c.writer.CurrentResult(); current {
				c.writeErr = err
			}
		default:
			return
		}
	}
}
