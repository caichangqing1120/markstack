// Package spellservice provides a pure-Go, bounded, collision-safe,
// two-generation spell-checking worker service with strict memory ownership
// and byte-level budgets. It has zero UI/Viva dependencies.
package spellservice

import (
	"context"
	"hash/maphash"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unsafe"

	"markstack/internal/spell"
)

const (
	DefaultQueueCap                = 64
	DefaultCacheCap                = 512
	DefaultMaxTextBytesPerEntry    = 64 << 10 // 64 KiB
	DefaultMaxMisspellingsPerEntry = 256
	DefaultMaxResultBytesPerEntry  = 16 << 10 // 16 KiB
	DefaultMaxCacheBytes           = 4 << 20  // 4 MiB
	DefaultMaxPendingBytes         = 4 << 20  // 4 MiB
	DefaultDebounce                = 300 * time.Millisecond

	defaultUnderlineCacheCap = 256
	misspellingSize          = int(unsafe.Sizeof(spell.Misspelling{}))
	entryHeaderBytes         = int(unsafe.Sizeof(cacheEntry{}))
)

// DefaultWorkers returns the default bounded worker count for the current OS:
// 1 on macOS (serialized AppKit NSSpellChecker) and at most 2 on Windows/Linux.
func DefaultWorkers() int {
	if runtime.GOOS == "darwin" {
		return 1
	}
	if runtime.NumCPU() >= 2 {
		return 2
	}
	return 1
}

// Config configures a bounded spellservice.Service.
type Config struct {
	Workers                 int
	QueueCap                int
	CacheCap                int
	MaxTextBytesPerEntry    int
	MaxMisspellingsPerEntry int
	MaxResultBytesPerEntry  int
	MaxCacheBytes           int
	MaxPendingBytes         int
	Debounce                time.Duration
	HashFunc                func(string) uint64
	OnReady                 func()
	OnPanic                 func(name string, val any, stack []byte)
}

func (c Config) withDefaults() Config {
	if c.Workers <= 0 {
		c.Workers = DefaultWorkers()
	}
	if c.QueueCap <= 0 {
		c.QueueCap = DefaultQueueCap
	}
	if c.CacheCap <= 0 {
		c.CacheCap = DefaultCacheCap
	}
	if c.MaxTextBytesPerEntry <= 0 {
		c.MaxTextBytesPerEntry = DefaultMaxTextBytesPerEntry
	}
	if c.MaxMisspellingsPerEntry <= 0 {
		c.MaxMisspellingsPerEntry = DefaultMaxMisspellingsPerEntry
	}
	if c.MaxResultBytesPerEntry <= 0 {
		c.MaxResultBytesPerEntry = DefaultMaxResultBytesPerEntry
	}
	if c.MaxCacheBytes <= 0 {
		c.MaxCacheBytes = DefaultMaxCacheBytes
	}
	if c.MaxPendingBytes <= 0 {
		c.MaxPendingBytes = DefaultMaxPendingBytes
	}
	if c.Debounce <= 0 {
		c.Debounce = DefaultDebounce
	}
	return c
}

// Stats reports a point-in-time snapshot of the service's bounded caches and queue.
type Stats struct {
	Seq          uint64
	Workers      int
	Started      bool
	Closed       bool
	CurEntries   int
	PrevEntries  int
	CacheBytes   int
	PendingJobs  int
	QueuedJobs   int
	PendingBytes int
}

// UnderlineRect stores relative underline geometry in pure Go without UI imports.
type UnderlineRect struct {
	X      float32
	Y      float32
	Width  float32
	Height float32
}

// UnderlineCacheKey keys block-relative underline geometry for zero-redraw painting.
type UnderlineCacheKey struct {
	DocID       int
	BlockIdx    int
	VisibleHash uint64
	VisibleLen  int
	WidthBits   uint32
	HeightBits  uint32
	FontGen     uint32
	Seq         uint64
}

type underlineCacheEntry struct {
	key     UnderlineCacheKey
	visible string
	rects   []UnderlineRect
}

type cacheEntry struct {
	hash     uint64
	seq      uint64
	length   int
	lang     string
	text     string
	result   []spell.Misspelling
	estBytes int
	older    *cacheEntry // toward head (oldest)
	newer    *cacheEntry // toward tail (newest)
}

type cacheGen struct {
	buckets map[uint64][]*cacheEntry
	head    *cacheEntry // oldest
	tail    *cacheEntry // newest
	count   int
	bytes   int
}

func (g *cacheGen) lookup(hash, seq uint64, text, lang string) *cacheEntry {
	for _, e := range g.buckets[hash] {
		if e.seq == seq && e.length == len(text) && e.lang == lang && e.text == text {
			return e
		}
	}
	return nil
}

func (g *cacheGen) insert(e *cacheEntry) {
	if g.buckets == nil {
		g.buckets = make(map[uint64][]*cacheEntry, 32)
	}
	g.buckets[e.hash] = append(g.buckets[e.hash], e)
	e.older = g.tail
	e.newer = nil
	if g.tail != nil {
		g.tail.newer = e
	} else {
		g.head = e
	}
	g.tail = e
	g.count++
	g.bytes += e.estBytes
}

func (g *cacheGen) remove(e *cacheEntry) {
	if e.older != nil {
		e.older.newer = e.newer
	} else {
		g.head = e.newer
	}
	if e.newer != nil {
		e.newer.older = e.older
	} else {
		g.tail = e.older
	}
	e.older = nil
	e.newer = nil

	bucket := g.buckets[e.hash]
	for i, cand := range bucket {
		if cand == e {
			last := len(bucket) - 1
			bucket[i] = bucket[last]
			bucket[last] = nil
			bucket = bucket[:last]
			if len(bucket) == 0 {
				delete(g.buckets, e.hash)
			} else {
				g.buckets[e.hash] = bucket
			}
			break
		}
	}
	g.count--
	g.bytes -= e.estBytes
}

func (g *cacheGen) evictOldest() *cacheEntry {
	e := g.head
	if e == nil {
		return nil
	}
	g.remove(e)
	return e
}

func (g *cacheGen) reset() {
	g.buckets = nil
	g.head = nil
	g.tail = nil
	g.count = 0
	g.bytes = 0
}

type spellJob struct {
	hash    uint64
	seq     uint64
	length  int
	lang    string
	text    string
	queued  bool
	removed bool
	qPrev   *spellJob
	qNext   *spellJob
}

// Service manages a bounded pool of resident spell-check workers and a
// collision-safe two-generation result cache.
//
// Concurrency contract:
//   - All mutable internal state is exclusively protected by mu.
//   - mu is NEVER held while calling checker.Check, OnReady, OnPanic, cancel funcs,
//     or wg.Wait.
type Service struct {
	checker    spell.Checker
	cfg        Config
	seed       maphash.Seed
	hash       func(string) uint64
	rootCtx    context.Context
	rootCancel context.CancelFunc
	notify     chan struct{}
	stopCh     chan struct{}
	wg         sync.WaitGroup

	mu           sync.Mutex
	cur          cacheGen
	prev         cacheGen
	cacheBytes   int
	pending      map[uint64][]*spellJob
	pendingCount int
	pendingBytes int
	qHead        *spellJob
	qTail        *spellJob
	qLen         int
	queuedBytes  int
	seq          uint64
	closed       bool
	started      bool
	genCtx       context.Context
	genCancel    context.CancelFunc
	idleUntil    time.Time
	timer        *time.Timer

	underlines     map[UnderlineCacheKey]*underlineCacheEntry
	underlineOrder []UnderlineCacheKey
}

// New creates a new bounded spell service wrapping checker.
// Workers are started lazily on the first cache miss.
func New(checker spell.Checker, cfg Config) *Service {
	cfg = cfg.withDefaults()
	seed := maphash.MakeSeed()
	hashFn := cfg.HashFunc
	if hashFn == nil {
		hashFn = func(s string) uint64 {
			return maphash.String(seed, s)
		}
	}
	rootCtx, rootCancel := context.WithCancel(context.Background())
	genCtx, genCancel := context.WithCancel(rootCtx)
	return &Service{
		checker:    checker,
		cfg:        cfg,
		seed:       seed,
		hash:       hashFn,
		rootCtx:    rootCtx,
		rootCancel: rootCancel,
		notify:     make(chan struct{}, 1),
		stopCh:     make(chan struct{}),
		genCtx:     genCtx,
		genCancel:  genCancel,
	}
}

// HasASCIILatinLetter reports whether s contains at least one ASCII Latin letter.
func HasASCIILatinLetter(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') {
			return true
		}
	}
	return false
}

// Checker returns the underlying spell.Checker.
func (s *Service) Checker() spell.Checker {
	if s == nil {
		return nil
	}
	return s.checker
}

// HashText computes the service's 64-bit hash for s without allocating.
func (s *Service) HashText(text string) uint64 {
	if s == nil {
		return 0
	}
	return s.hash(text)
}

// Seq returns the current cache generation sequence number.
func (s *Service) Seq() uint64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	seq := s.seq
	s.mu.Unlock()
	return seq
}

// Stats returns a thread-safe snapshot of internal cache and queue budgets.
func (s *Service) Stats() Stats {
	if s == nil {
		return Stats{}
	}
	s.mu.Lock()
	st := Stats{
		Seq:          s.seq,
		Workers:      s.cfg.Workers,
		Started:      s.started,
		Closed:       s.closed,
		CurEntries:   s.cur.count,
		PrevEntries:  s.prev.count,
		CacheBytes:   s.cacheBytes,
		PendingJobs:  s.pendingCount,
		QueuedJobs:   s.qLen,
		PendingBytes: s.pendingBytes,
	}
	s.mu.Unlock()
	return st
}

// ScheduleDebounce defers spell checking during active typing and invokes
// OnReady once the debounce window elapses.
func (s *Service) ScheduleDebounce() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	debounce := s.cfg.Debounce
	s.idleUntil = time.Now().Add(debounce)
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(debounce+10*time.Millisecond, func() {
		s.mu.Lock()
		closed := s.closed
		onReady := s.cfg.OnReady
		s.mu.Unlock()
		if !closed && onReady != nil {
			onReady()
		}
	})
	s.mu.Unlock()
}

// IsDebouncing reports whether the debounce window is currently active.
func (s *Service) IsDebouncing() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	debouncing := !s.idleUntil.IsZero() && time.Now().Before(s.idleUntil)
	s.mu.Unlock()
	return debouncing
}

// LookupOrSchedule returns cached misspellings immediately without blocking.
// On a cache miss, it clones text into owned storage and schedules an
// asynchronous check on the bounded worker pool.
//
// Returns (nil, true) immediately if text is empty, has no ASCII Latin letters,
// exceeds MaxTextBytesPerEntry, or the checker/service is unavailable.
func (s *Service) LookupOrSchedule(text, lang string) ([]spell.Misspelling, bool) {
	if s == nil || s.checker == nil || !s.checker.Available() {
		return nil, true
	}
	if text == "" || len(text) > s.cfg.MaxTextBytesPerEntry || !HasASCIILatinLetter(text) {
		return nil, true
	}
	h := s.hash(text)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, true
	}
	seq := s.seq

	// 1. Check current generation (zero allocation on hit).
	if e := s.cur.lookup(h, seq, text, lang); e != nil {
		res := e.result
		s.mu.Unlock()
		return res, true
	}

	// 2. Check previous generation and promote hot hit into cur.
	if e := s.prev.lookup(h, seq, text, lang); e != nil {
		s.prev.remove(e)
		s.cacheBytes -= e.estBytes
		s.insertCurLocked(e)
		res := e.result
		s.mu.Unlock()
		return res, true
	}

	// 3. Deduplicate against pending (queued or in-flight) jobs.
	if s.hasPendingLocked(h, seq, text, lang) {
		s.mu.Unlock()
		return nil, false
	}

	// 4. Enforce pending byte budget before cloning/enqueueing.
	textLen := len(text)
	if textLen > s.cfg.MaxPendingBytes {
		s.mu.Unlock()
		return nil, false
	}
	inFlightBytes := s.pendingBytes - s.queuedBytes
	if inFlightBytes+textLen > s.cfg.MaxPendingBytes {
		s.mu.Unlock()
		return nil, false
	}

	// Clone text on enqueue to sever references to large document backing arrays.
	ownedText := strings.Clone(text)
	ownedLang := strings.Clone(lang)
	job := &spellJob{
		hash:   h,
		seq:    seq,
		length: len(ownedText),
		lang:   ownedLang,
		text:   ownedText,
		queued: true,
	}
	s.enqueueLocked(job)

	// Evict oldest unstarted jobs until QueueCap and MaxPendingBytes hold.
	for s.qLen > s.cfg.QueueCap || s.pendingBytes > s.cfg.MaxPendingBytes {
		old := s.qHead
		if old == nil || old == job {
			break
		}
		s.unlinkQueueLocked(old)
		s.removePendingLocked(old)
	}

	s.ensureStartedLocked()
	s.signalNotify()
	s.mu.Unlock()
	return nil, false
}

// Learn adds word to the underlying checker dictionary and invalidates caches.
func (s *Service) Learn(word string) error {
	if s == nil || s.checker == nil {
		return nil
	}
	err := s.checker.Learn(word)
	s.Invalidate()
	return err
}

// Ignore ignores word in the underlying checker and invalidates caches.
func (s *Service) Ignore(word string) {
	if s == nil || s.checker == nil {
		return
	}
	s.checker.Ignore(word)
	s.Invalidate()
}

// Invalidate advances the cache generation, cancels all in-flight checks from
// the prior generation, and clears cached results, pending jobs, and underline
// geometry caches.
func (s *Service) Invalidate() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.seq++
	oldCancel := s.genCancel
	s.genCtx, s.genCancel = context.WithCancel(s.rootCtx)
	s.cur.reset()
	s.prev.reset()
	s.cacheBytes = 0
	s.clearPendingLocked()
	s.clearUnderlinesLocked()
	s.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
}

// Shutdown permanently stops the service, cancels all active contexts, stops
// timers, and waits for all worker goroutines to exit. Safe to call multiple times.
func (s *Service) Shutdown() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	genCancel := s.genCancel
	s.genCancel = nil
	rootCancel := s.rootCancel
	started := s.started
	s.cur.reset()
	s.prev.reset()
	s.cacheBytes = 0
	s.clearPendingLocked()
	s.clearUnderlinesLocked()
	close(s.stopCh)
	s.mu.Unlock()

	if genCancel != nil {
		genCancel()
	}
	if rootCancel != nil {
		rootCancel()
	}
	if started {
		s.wg.Wait()
	}
}

// LookupUnderlineRects looks up cached block-relative underline rects.
// Both key equality and exact visible snapshot equality are verified.
func (s *Service) LookupUnderlineRects(key UnderlineCacheKey, visible string) ([]UnderlineRect, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	if s.closed || s.underlines == nil {
		s.mu.Unlock()
		return nil, false
	}
	e, ok := s.underlines[key]
	if !ok || e.visible != visible {
		s.mu.Unlock()
		return nil, false
	}
	rects := e.rects
	s.mu.Unlock()
	return rects, true
}

// StoreUnderlineRects stores block-relative underline rects with an owned
// visible string snapshot and compact rect slice.
func (s *Service) StoreUnderlineRects(key UnderlineCacheKey, visible string, rects []UnderlineRect) {
	if s == nil {
		return
	}
	ownedVisible := strings.Clone(visible)
	var compact []UnderlineRect
	if len(rects) > 0 {
		compact = make([]UnderlineRect, len(rects))
		copy(compact, rects)
	}

	s.mu.Lock()
	if s.closed || key.Seq != s.seq {
		s.mu.Unlock()
		return
	}
	if s.underlines == nil {
		s.underlines = make(map[UnderlineCacheKey]*underlineCacheEntry, 32)
	}
	if _, exists := s.underlines[key]; !exists {
		if len(s.underlines) >= defaultUnderlineCacheCap && len(s.underlineOrder) > 0 {
			oldest := s.underlineOrder[0]
			s.underlineOrder = s.underlineOrder[1:]
			delete(s.underlines, oldest)
		}
		s.underlineOrder = append(s.underlineOrder, key)
	}
	s.underlines[key] = &underlineCacheEntry{
		key:     key,
		visible: ownedVisible,
		rects:   compact,
	}
	s.mu.Unlock()
}

func (s *Service) ensureStartedLocked() {
	if s.started {
		return
	}
	s.started = true
	for range s.cfg.Workers {
		s.wg.Add(1)
		go s.workerLoop()
	}
}

func (s *Service) signalNotify() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Service) workerLoop() {
	defer s.wg.Done()
	for {
		job, jobCtx, ok := s.dequeue()
		if !ok {
			select {
			case <-s.stopCh:
				return
			case <-s.notify:
				continue
			}
		}
		s.runJob(job, jobCtx)
	}
}

func (s *Service) dequeue() (*spellJob, context.Context, bool) {
	s.mu.Lock()
	if s.closed || s.qHead == nil {
		s.mu.Unlock()
		return nil, nil, false
	}
	job := s.qHead
	s.unlinkQueueLocked(job)
	jobCtx := s.genCtx
	if s.qHead != nil {
		s.signalNotify()
	}
	s.mu.Unlock()
	return job, jobCtx, true
}

func (s *Service) runJob(job *spellJob, jobCtx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			s.mu.Lock()
			if !job.removed {
				s.removePendingLocked(job)
			}
			onPanic := s.cfg.OnPanic
			s.mu.Unlock()
			if onPanic != nil {
				onPanic("spell.check", r, stack)
			}
		}
	}()

	// Execute checker strictly outside mu.
	raw := s.checker.Check(jobCtx, job.text, job.lang)
	cancelled := jobCtx != nil && jobCtx.Err() != nil

	var compact []spell.Misspelling
	var independentWordBytes int
	if !cancelled {
		compact, independentWordBytes = compactMisspellings(
			job.text,
			raw,
			s.cfg.MaxMisspellingsPerEntry,
			s.cfg.MaxResultBytesPerEntry,
		)
	}
	estBytes := entryHeaderBytes + len(job.text) + len(compact)*misspellingSize + independentWordBytes

	shouldNotify := false
	s.mu.Lock()
	if !job.removed {
		s.removePendingLocked(job)
	}
	if !s.closed && !cancelled && s.seq == job.seq && (jobCtx == nil || jobCtx.Err() == nil) {
		entry := &cacheEntry{
			hash:     job.hash,
			seq:      job.seq,
			length:   job.length,
			lang:     job.lang,
			text:     job.text,
			result:   compact,
			estBytes: estBytes,
		}
		s.insertCurLocked(entry)
		shouldNotify = len(compact) > 0
	}
	onReady := s.cfg.OnReady
	s.mu.Unlock()

	if shouldNotify && onReady != nil {
		onReady()
	}
}

func (s *Service) insertCurLocked(e *cacheEntry) {
	// If an identical entry already exists in cur, replace it cleanly.
	if existing := s.cur.lookup(e.hash, e.seq, e.text, e.lang); existing != nil {
		s.cur.remove(existing)
		s.cacheBytes -= existing.estBytes
	}
	// If even a single entry exceeds MaxCacheBytes, do not store it so cacheBytes <= MaxCacheBytes always holds.
	if e.estBytes > s.cfg.MaxCacheBytes {
		return
	}
	// Rotate cur -> prev when cur reaches single-generation CacheCap.
	if s.cur.count >= s.cfg.CacheCap {
		s.cacheBytes -= s.prev.bytes
		s.prev.reset()
		s.prev = s.cur
		s.cur = cacheGen{}
	}
	s.cur.insert(e)
	s.cacheBytes += e.estBytes

	// Enforce total cache byte budget: drop prev first, then FIFO-evict oldest cur entries.
	if s.cacheBytes > s.cfg.MaxCacheBytes && s.prev.count > 0 {
		s.cacheBytes -= s.prev.bytes
		s.prev.reset()
	}
	for s.cacheBytes > s.cfg.MaxCacheBytes && s.cur.count > 0 {
		evicted := s.cur.evictOldest()
		if evicted == nil {
			break
		}
		s.cacheBytes -= evicted.estBytes
	}
}

func (s *Service) hasPendingLocked(hash, seq uint64, text, lang string) bool {
	for _, j := range s.pending[hash] {
		if j.seq == seq && j.length == len(text) && j.lang == lang && j.text == text {
			return true
		}
	}
	return false
}

func (s *Service) enqueueLocked(job *spellJob) {
	if s.pending == nil {
		s.pending = make(map[uint64][]*spellJob, 16)
	}
	s.pending[job.hash] = append(s.pending[job.hash], job)
	s.pendingCount++
	s.pendingBytes += job.length

	job.qPrev = s.qTail
	job.qNext = nil
	if s.qTail != nil {
		s.qTail.qNext = job
	} else {
		s.qHead = job
	}
	s.qTail = job
	s.qLen++
	s.queuedBytes += job.length
}

func (s *Service) unlinkQueueLocked(job *spellJob) {
	if !job.queued {
		return
	}
	if job.qPrev != nil {
		job.qPrev.qNext = job.qNext
	} else {
		s.qHead = job.qNext
	}
	if job.qNext != nil {
		job.qNext.qPrev = job.qPrev
	} else {
		s.qTail = job.qPrev
	}
	job.qPrev = nil
	job.qNext = nil
	job.queued = false
	s.qLen--
	s.queuedBytes -= job.length
}

func (s *Service) removePendingLocked(job *spellJob) {
	if job.removed {
		return
	}
	job.removed = true
	bucket := s.pending[job.hash]
	for i, cand := range bucket {
		if cand == job {
			last := len(bucket) - 1
			bucket[i] = bucket[last]
			bucket[last] = nil
			bucket = bucket[:last]
			if len(bucket) == 0 {
				delete(s.pending, job.hash)
			} else {
				s.pending[job.hash] = bucket
			}
			break
		}
	}
	s.pendingCount--
	s.pendingBytes -= job.length
}

func (s *Service) clearPendingLocked() {
	for _, bucket := range s.pending {
		for _, job := range bucket {
			job.removed = true
			job.queued = false
			job.qPrev = nil
			job.qNext = nil
		}
	}
	s.pending = nil
	s.pendingCount = 0
	s.pendingBytes = 0
	s.qHead = nil
	s.qTail = nil
	s.qLen = 0
	s.queuedBytes = 0
}

func (s *Service) clearUnderlinesLocked() {
	s.underlines = nil
	s.underlineOrder = nil
}

func compactMisspellings(ownedText string, raw []spell.Misspelling, maxCount, maxBytes int) ([]spell.Misspelling, int) {
	if len(raw) == 0 || maxCount <= 0 || maxBytes <= 0 {
		return nil, 0
	}
	limit := min(len(raw), maxCount)
	keepCount := 0
	usedBytes := 0
	for i := 0; i < limit; i++ {
		m := raw[i]
		cost := misspellingSize
		if !wordOwnedByText(ownedText, m) {
			cost += len(m.Word)
		}
		if usedBytes+cost > maxBytes {
			break
		}
		usedBytes += cost
		keepCount++
	}
	if keepCount == 0 {
		return nil, 0
	}
	// Allocate a brand-new exact-capacity slice (cap == len) so raw's backing array is never retained.
	compact := make([]spell.Misspelling, keepCount)
	independentWordBytes := 0
	for i := 0; i < keepCount; i++ {
		m := raw[i]
		if wordOwnedByText(ownedText, m) {
			m.Word = ownedText[m.Start:m.End]
		} else {
			m.Word = strings.Clone(m.Word)
			independentWordBytes += len(m.Word)
		}
		compact[i] = m
	}
	return compact, independentWordBytes
}

func wordOwnedByText(ownedText string, m spell.Misspelling) bool {
	return 0 <= m.Start && m.Start <= m.End && m.End <= len(ownedText) && ownedText[m.Start:m.End] == m.Word
}
