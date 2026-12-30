// Package mediadecode schedules bounded, viewport-first local image decoding.
// It owns no UI objects. Callbacks receive immutable BGRA pixels.
package mediadecode

import (
	"bytes"
	"container/heap"
	"crypto/sha256"
	"errors"
	"image"
	"io"
	"os"
	"runtime"
	"sync"
	"time"

	"markstack/internal/imagecodec"
)

type Priority uint8

const (
	PriorityViewport Priority = 0
	PriorityPrefetch Priority = 1
)

type JobKey struct {
	CleanPath   string
	ModTimeNano int64
	Size        int64
}
type Result struct {
	Key       JobKey
	Pixels    imagecodec.Pixels
	Animation *imagecodec.Animation
	Digest    [32]byte
	DataSize  int
	Err       error
}
type Reader func(JobKey) ([]byte, error)
type Options struct {
	Workers, MaxQueue int
	MaxInFlightBytes  int64
	ReadFile          Reader
	Decode            func([]byte) (imagecodec.Pixels, error)
}

var (
	ErrClosed         = errors.New("image decode pool closed")
	ErrEvicted        = errors.New("image decode queue full")
	ErrChanged        = errors.New("image changed during read")
	ErrBudgetExceeded = errors.New("image decode exceeds in-flight memory budget")
)

type job struct {
	reserved   int64
	key        JobKey
	priority   Priority
	seq, order uint64
	index      int
	read       Reader
	callbacks  []func(Result)
}
type jobHeap []*job

func (h jobHeap) Len() int { return len(h) }
func (h jobHeap) Less(i, j int) bool {
	if h[i].priority != h[j].priority {
		return h[i].priority < h[j].priority
	}
	if h[i].seq != h[j].seq {
		if h[i].priority == PriorityViewport {
			return h[i].seq > h[j].seq
		}
		return h[i].seq < h[j].seq
	}
	return h[i].order < h[j].order
}
func (h jobHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *jobHeap) Push(x any)   { j := x.(*job); j.index = len(*h); *h = append(*h, j) }
func (h *jobHeap) Pop() any {
	a := *h
	j := a[len(a)-1]
	a[len(a)-1] = nil
	*h = a[:len(a)-1]
	j.index = -1
	return j
}

type Stats struct {
	Queued, Running, Workers, MaxQueue int
	InFlightBytes, PeakBytes           int64
	Submitted, Promoted, Evicted       uint64
}
type Pool struct {
	reading bool
	mu      sync.Mutex
	cond    *sync.Cond
	queue   jobHeap
	jobs    map[JobKey]*job
	options Options
	closed  bool
	done    chan struct{}
	idle    chan struct{}
	wg      sync.WaitGroup
	stats   Stats
	order   uint64
}

func New(o Options) *Pool {
	if o.Workers <= 0 {
		o.Workers = max(2, min(4, runtime.GOMAXPROCS(0)/2))
	}
	o.Workers = min(o.Workers, 4)
	if o.MaxQueue <= 0 {
		o.MaxQueue = 128
	}
	o.MaxQueue = min(o.MaxQueue, 128)
	if o.MaxInFlightBytes <= 0 {
		o.MaxInFlightBytes = 128 << 20
	}
	o.MaxInFlightBytes = min(o.MaxInFlightBytes, 128<<20)
	if o.ReadFile == nil {
		o.ReadFile = readFile
	}
	p := &Pool{options: o, jobs: make(map[JobKey]*job), done: make(chan struct{}), idle: make(chan struct{})}
	close(p.idle)
	p.cond = sync.NewCond(&p.mu)
	p.stats.Workers, p.stats.MaxQueue = o.Workers, o.MaxQueue
	for range o.Workers {
		p.wg.Add(1)
		go p.worker()
	}
	return p
}

// Submit merges callbacks for an identical queued or running revision.
func (p *Pool) Submit(k JobKey, priority Priority, seq uint64, cb func(Result)) bool {
	return p.SubmitWithReader(k, priority, seq, nil, cb)
}

// SubmitWithReader lets the caller retain its root-bounded asset authority.
// The reader must check that the returned bytes belong to the requested revision.
func (p *Pool) SubmitWithReader(k JobKey, priority Priority, seq uint64, read Reader, cb func(Result)) bool {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false
	}
	if j := p.jobs[k]; j != nil {
		if cb != nil {
			j.callbacks = append(j.callbacks, cb)
		}
		if j.index >= 0 && priority == PriorityViewport && (priority < j.priority || seq > j.seq) {
			if priority < j.priority {
				p.stats.Promoted++
			}
			j.priority = priority
			j.seq = seq
			heap.Fix(&p.queue, j.index)
		}
		p.mu.Unlock()
		return true
	}
	var evicted *job
	if len(p.queue) >= p.options.MaxQueue {
		for _, j := range p.queue {
			if j.priority == PriorityPrefetch && (evicted == nil || j.order < evicted.order) {
				evicted = j
			}
		}
		if evicted == nil {
			p.mu.Unlock()
			if cb != nil {
				cb(Result{Key: k, Err: ErrEvicted})
			}
			return false
		}
		heap.Remove(&p.queue, evicted.index)
		delete(p.jobs, evicted.key)
		p.stats.Evicted++
	}
	select {
	case <-p.idle:
		p.idle = make(chan struct{})
	default:
	}
	p.order++
	if read == nil {
		read = p.options.ReadFile
	}
	j := &job{key: k, priority: priority, seq: seq, order: p.order, read: read, index: -1}
	if cb != nil {
		j.callbacks = append(j.callbacks, cb)
	}
	p.jobs[k] = j
	heap.Push(&p.queue, j)
	p.stats.Submitted++
	p.cond.Broadcast()
	p.mu.Unlock()
	if evicted != nil {
		for _, f := range evicted.callbacks {
			f(Result{Key: evicted.key, Err: ErrEvicted})
		}
	}
	return true
}
func (p *Pool) Pending(k JobKey) bool { p.mu.Lock(); defer p.mu.Unlock(); return p.jobs[k] != nil }

func (p *Pool) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.stats
	s.Queued = len(p.queue)
	return s
}
func (p *Pool) WaitIdle(timeout time.Duration) bool {
	p.mu.Lock()
	idle := p.idle
	p.mu.Unlock()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-idle:
		return true
	case <-timer.C:
		return false
	}
}

// Close cancels queued jobs and wakes budget waiters, then joins every worker.
// Callbacks must not call Close on their own worker pool.
func (p *Pool) Close() {
	p.mu.Lock()
	if p.closed {
		done := p.done
		p.mu.Unlock()
		<-done
		return
	}
	p.closed = true
	for len(p.queue) > 0 {
		j := heap.Pop(&p.queue).(*job)
		delete(p.jobs, j.key)
	}
	p.cond.Broadcast()
	p.mu.Unlock()
	p.wg.Wait()
	p.mu.Lock()
	p.markIdle()
	close(p.done)
	p.mu.Unlock()
}
func (p *Pool) markIdle() {
	if len(p.jobs) == 0 {
		select {
		case <-p.idle:
		default:
			close(p.idle)
		}
	}
}

// Acquire the read slot, memory reservation and next job together. A worker
// waiting for I/O or budget must not remove a prefetch job from the priority
// queue before a newer viewport request can overtake or promote it.
func (p *Pool) nextJob() *job {
	reserved := min(int64(imagecodec.MaxBytes), p.options.MaxInFlightBytes)
	p.mu.Lock()
	defer p.mu.Unlock()
	for !p.closed && (len(p.queue) == 0 || p.reading || p.stats.InFlightBytes+reserved > p.options.MaxInFlightBytes) {
		p.cond.Wait()
	}
	if p.closed {
		return nil
	}
	j := heap.Pop(&p.queue).(*job)
	p.reading = true
	j.reserved = reserved
	p.stats.InFlightBytes += reserved
	p.stats.PeakBytes = max(p.stats.PeakBytes, p.stats.InFlightBytes)
	p.stats.Running++
	return j
}

func (p *Pool) worker() {
	defer p.wg.Done()
	for {
		j := p.nextJob()
		if j == nil {
			return
		}
		r := p.decode(j)
		// Keep the job in the map while delivering callbacks. Concurrent submissions
		// append to the same list, and are drained before the revision becomes idle.
		for {
			p.mu.Lock()
			callbacks := j.callbacks
			j.callbacks = nil
			if len(callbacks) == 0 {
				delete(p.jobs, j.key)
				p.stats.InFlightBytes -= j.reserved
				p.cond.Broadcast()
				p.stats.Running--
				p.markIdle()
				p.mu.Unlock()
				break
			}
			closed := p.closed
			p.mu.Unlock()
			if !closed {
				for _, cb := range callbacks {
					cb(r)
				}
			}
		}
	}
}

func (p *Pool) readImage(j *job) ([]byte, int64, error) {
	data, err := j.read(j.key)
	if err != nil {
		return nil, 0, err
	}
	if len(data) > imagecodec.MaxBytes {
		return nil, 0, imagecodec.ErrTooLarge
	}
	if int64(len(data)) > j.reserved {
		return nil, 0, ErrBudgetExceeded
	}
	var pixels int64
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		if !imagecodec.ValidDimensions(cfg.Width, cfg.Height) {
			return nil, 0, imagecodec.ErrTooLarge
		}
		pixels = int64(cfg.Width) * int64(cfg.Height) * 12
	} else {
		pixels = pixelReservation(data)
	}
	// Reserve the whole decoded animation before entering the decoder.
	// Smaller pools can still display a static poster.
	if p.options.Decode == nil {
		animated := imagecodec.AnimationReservation(data)
		if animated+int64(len(data)) <= p.options.MaxInFlightBytes {
			pixels = max(pixels, animated)
		}
	}
	actual := int64(len(data)) + pixels
	if actual > p.options.MaxInFlightBytes {
		return nil, 0, ErrBudgetExceeded
	}
	return data, actual, nil
}

func (p *Pool) decode(j *job) Result {
	data, actual, err := p.readImage(j)
	// Only the reader may grow its reservation. Decoders already running
	// can always finish and release theirs while it waits.
	p.mu.Lock()
	for !p.closed && p.stats.InFlightBytes-j.reserved+actual > p.options.MaxInFlightBytes {
		p.cond.Wait()
	}
	if p.closed {
		actual, err = 0, ErrClosed
	}
	p.stats.InFlightBytes += actual - j.reserved
	p.stats.PeakBytes = max(p.stats.PeakBytes, p.stats.InFlightBytes)
	j.reserved = actual
	p.reading = false
	p.cond.Broadcast()
	p.mu.Unlock()

	if err != nil {
		return Result{Key: j.key, Err: err}
	}
	r := Result{Key: j.key, DataSize: len(data), Digest: sha256.Sum256(data)}
	if p.options.Decode != nil {
		r.Pixels, r.Err = p.options.Decode(data)
	} else if needed := imagecodec.AnimationReservation(data); needed > 0 && needed <= actual-int64(len(data)) {
		result, e := imagecodec.DecodeAnimatedPreview(data, int(needed))
		r.Pixels, r.Animation, r.Err = result.Pixels, result.Animation, e
	} else {
		r.Pixels, _, r.Err = imagecodec.DecodePixels(data)
	}
	return r
}

func readFile(k JobKey) ([]byte, error) {
	f, e := os.Open(k.CleanPath)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	before, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !before.Mode().IsRegular() || before.Size() > imagecodec.MaxBytes {
		return nil, imagecodec.ErrTooLarge
	}
	if before.Size() != k.Size || before.ModTime().UnixNano() != k.ModTimeNano {
		return nil, ErrChanged
	}
	b, e := io.ReadAll(io.LimitReader(f, imagecodec.MaxBytes+1))
	if e != nil {
		return nil, e
	}
	after, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if before.Size() != after.Size() || before.ModTime() != after.ModTime() {
		return nil, ErrChanged
	}
	return b, nil
}

// Validated dimensions derived from the image header or static SVG viewport
// bound the pixel reservation. Invalid inputs retain the full ceiling so they
// can never bypass the in-flight budget.
func pixelReservation(data []byte) int64 {
	ceiling := int64(imagecodec.MaxPixels) * 12
	width, height, err := imagecodec.ProbeDimensions(data)
	if err != nil || !imagecodec.ValidDimensions(width, height) {
		return ceiling
	}
	return int64(width) * int64(height) * 12
}
