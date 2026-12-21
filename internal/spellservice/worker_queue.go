package spellservice

import (
	"context"
	"runtime/debug"
	"strings"

	"markstack/internal/spell"
)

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
