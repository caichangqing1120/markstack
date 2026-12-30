package spellservice

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"markstack/internal/spell"
)

type funcChecker struct {
	available bool
	backend   string
	checkFn   func(ctx context.Context, text, lang string) []spell.Misspelling
	learnFn   func(word string) error
	ignoreFn  func(word string)
}

func (f *funcChecker) Available() bool { return f.available }
func (f *funcChecker) Backend() string {
	if f.backend == "" {
		return "func-mock"
	}
	return f.backend
}
func (f *funcChecker) Check(ctx context.Context, text, lang string) []spell.Misspelling {
	if f.checkFn == nil {
		return nil
	}
	return f.checkFn(ctx, text, lang)
}
func (f *funcChecker) Suggest(word, lang string) []string { return nil }
func (f *funcChecker) Learn(word string) error {
	if f.learnFn != nil {
		return f.learnFn(word)
	}
	return nil
}
func (f *funcChecker) Ignore(word string) {
	if f.ignoreFn != nil {
		f.ignoreFn(word)
	}
}

func waitForCacheHit(t *testing.T, svc *Service, text, lang string) []spell.Misspelling {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if res, ok := svc.LookupOrSchedule(text, lang); ok {
			return res
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for spell result for %q", text[:min(len(text), 40)])
	return nil
}

func ptrInRange(p *byte, base *byte, length int) bool {
	if p == nil || base == nil || length <= 0 {
		return false
	}
	addr := uintptr(unsafe.Pointer(p))
	start := uintptr(unsafe.Pointer(base))
	end := start + uintptr(length)
	return addr >= start && addr < end
}

func TestH51_WorkerConcurrencyCapAndQueueBound(t *testing.T) {
	wantDefault := DefaultWorkers()
	if runtime.GOOS == "darwin" && wantDefault != 1 {
		t.Fatalf("darwin DefaultWorkers = %d, want 1", wantDefault)
	}
	if wantDefault < 1 || wantDefault > 2 {
		t.Fatalf("DefaultWorkers = %d, want in [1, 2]", wantDefault)
	}

	var active atomic.Int32
	var peak atomic.Int32
	var completed atomic.Int32

	checker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			cur := active.Add(1)
			for {
				old := peak.Load()
				if cur <= old || peak.CompareAndSwap(old, cur) {
					break
				}
			}
			select {
			case <-time.After(1 * time.Millisecond):
			case <-ctx.Done():
			}
			active.Add(-1)
			completed.Add(1)
			return []spell.Misspelling{{Start: 0, End: 3, Word: text[:min(3, len(text))]}}
		},
	}

	svc := New(checker, Config{
		QueueCap: 64,
	})
	defer svc.Shutdown()

	for i := range 500 {
		text := fmt.Sprintf("teh paragraph number %04d with typo", i)
		_, _ = svc.LookupOrSchedule(text, "en")
		st := svc.Stats()
		if st.QueuedJobs > 64 {
			t.Fatalf("queued jobs %d exceeded QueueCap 64", st.QueuedJobs)
		}
		if st.PendingBytes > DefaultMaxPendingBytes {
			t.Fatalf("pendingBytes %d exceeded MaxPendingBytes %d", st.PendingBytes, DefaultMaxPendingBytes)
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.Stats().PendingJobs == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if got := int(peak.Load()); got > wantDefault {
		t.Fatalf("peak concurrent Check calls = %d, want <= %d", got, wantDefault)
	}
	if completed.Load() == 0 {
		t.Fatal("expected some spell checks to complete")
	}

	svc.Shutdown()
	if !svc.Stats().Closed {
		t.Fatal("expected service closed after Shutdown")
	}
}

func TestH51_HashCollisionIsolation(t *testing.T) {
	mock := spell.NewMockChecker(
		map[string]bool{"cat": true, "the": true, "dog": true},
		nil,
	)
	svc := New(mock, Config{
		Workers:  1,
		CacheCap: 4,
		HashFunc: func(string) uint64 { return 0xDEADBEEF }, // constant collision
	})
	defer svc.Shutdown()

	res1 := waitForCacheHit(t, svc, "teh cat", "en")
	if len(res1) != 1 || res1[0].Word != "teh" {
		t.Fatalf("res1 = %+v, want [teh]", res1)
	}
	res2 := waitForCacheHit(t, svc, "the dog", "en")
	if len(res2) != 0 {
		t.Fatalf("collision leaked misspellings to clean text: %+v", res2)
	}

	// Push both into prev generation and verify collision isolation still holds across generations.
	for i := range 5 {
		_ = waitForCacheHit(t, svc, fmt.Sprintf("the dog %d", i), "en")
	}
	if got1 := waitForCacheHit(t, svc, "teh cat", "en"); len(got1) != 1 || got1[0].Word != "teh" {
		t.Fatalf("post-rotation res1 = %+v, want [teh]", got1)
	}
	if got2 := waitForCacheHit(t, svc, "the dog", "en"); len(got2) != 0 {
		t.Fatalf("post-rotation res2 = %+v, want empty", got2)
	}
}

func TestH51_MemoryOwnershipNoPinning8MiBAndCompactResultCopy(t *testing.T) {
	// Build an 8 MiB backing string and take a 128 B slice from its middle.
	const bigSize = 8 << 20
	buf := make([]byte, bigSize)
	for i := range buf {
		buf[i] = 'a'
	}
	const sliceOff = 4 << 20
	sample := "teh recieve badwordx badwordy " + strings.Repeat("x", 128-len("teh recieve badwordx badwordy "))
	copy(buf[sliceOff:], sample)
	bigDoc := string(buf)
	bigBase := unsafe.StringData(bigDoc)
	sub := bigDoc[sliceOff : sliceOff+128]
	if !ptrInRange(unsafe.StringData(sub), bigBase, bigSize) {
		t.Fatal("test precondition failed: sub does not alias bigDoc")
	}

	// Also build an external word sliced directly from bigDoc that does not match sub[Start:End].
	extWordFromBig := bigDoc[1024 : 1024+12]

	gate := make(chan struct{})
	// The worker can start before LookupOrSchedule returns. Keep the
	// notification until the test is ready to receive it.
	started := make(chan struct{}, 1)
	release := sync.OnceFunc(func() { close(gate) })
	var checkedArg string
	var checkMu sync.Mutex

	checker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			checkMu.Lock()
			checkedArg = text
			checkMu.Unlock()
			select {
			case started <- struct{}{}:
			default:
			}
			<-gate
			// Return 1,000 misspellings (exceeding MaxMisspellingsPerEntry=256)
			// including both matching sub-slices and an independent word aliasing bigDoc.
			out := make([]spell.Misspelling, 1000)
			out[0] = spell.Misspelling{Start: 0, End: 3, Word: sub[0:3]}       // matches text[0:3]
			out[1] = spell.Misspelling{Start: 4, End: 11, Word: sub[4:11]}     // matches text[4:11]
			out[2] = spell.Misspelling{Start: 0, End: 3, Word: extWordFromBig} // mismatches span -> must strings.Clone!
			for i := 3; i < len(out); i++ {
				out[i] = spell.Misspelling{Start: 12, End: 20, Word: sub[12:20]}
			}
			return out
		},
	}

	svc := New(checker, Config{
		Workers: 1,
	})
	defer svc.Shutdown()
	defer release()

	// Enqueue sub and a second queued job while worker is blocked on gate so we can inspect both in-flight and queued job.text.
	if _, ok := svc.LookupOrSchedule(sub, "en"); ok {
		t.Fatal("expected initial cache miss")
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("spell checker did not start")
	}

	sub2 := bigDoc[sliceOff+256 : sliceOff+256+128]
	if _, ok := svc.LookupOrSchedule(sub2, "en"); ok {
		t.Fatal("expected cache miss for sub2")
	}

	// Inspect queued job.text and checkedArg pointers: neither may fall inside bigDoc!
	svc.mu.Lock()
	if svc.qHead == nil {
		svc.mu.Unlock()
		t.Fatal("expected sub2 queued in svc.qHead")
	}
	queuedPtr := unsafe.StringData(svc.qHead.text)
	svc.mu.Unlock()
	if ptrInRange(queuedPtr, bigBase, bigSize) {
		t.Fatal("queued job.text pins 8 MiB backing array")
	}

	checkMu.Lock()
	argPtr := unsafe.StringData(checkedArg)
	checkMu.Unlock()
	if ptrInRange(argPtr, bigBase, bigSize) {
		t.Fatal("in-flight job.text pins 8 MiB backing array")
	}

	release()

	res := waitForCacheHit(t, svc, sub, "en")
	if len(res) == 0 || len(res) > DefaultMaxMisspellingsPerEntry {
		t.Fatalf("len(res) = %d, want in (0, %d]", len(res), DefaultMaxMisspellingsPerEntry)
	}
	if cap(res) != len(res) {
		t.Fatalf("result slice is not compact: cap=%d len=%d", cap(res), len(res))
	}

	// Verify entry.text and every m.Word do not alias bigDoc, and matching words alias entry.text.
	svc.mu.Lock()
	e := svc.cur.lookup(svc.hash(sub), svc.seq, sub, "en")
	if e == nil {
		svc.mu.Unlock()
		t.Fatal("expected cache entry in cur")
	}
	entryText := e.text
	entryEstBytes := e.estBytes
	svc.mu.Unlock()

	entryBase := unsafe.StringData(entryText)
	if ptrInRange(entryBase, bigBase, bigSize) {
		t.Fatal("cacheEntry.text pins 8 MiB backing array")
	}
	resultBytes := 0
	for i, m := range res {
		wPtr := unsafe.StringData(m.Word)
		if ptrInRange(wPtr, bigBase, bigSize) {
			t.Fatalf("res[%d].Word pins 8 MiB backing array", i)
		}
		resultBytes += misspellingSize
		if i == 2 {
			// Independent word: must NOT alias bigDoc and must be cloned.
			if m.Word != extWordFromBig {
				t.Fatalf("res[2].Word = %q, want %q", m.Word, extWordFromBig)
			}
			resultBytes += len(m.Word)
		} else {
			// In-span word: must share owned entryText storage.
			if !ptrInRange(wPtr, entryBase, len(entryText)) {
				t.Fatalf("res[%d].Word does not share owned entry.text storage", i)
			}
		}
	}
	if resultBytes > DefaultMaxResultBytesPerEntry {
		t.Fatalf("resultBytes = %d exceeds DefaultMaxResultBytesPerEntry %d", resultBytes, DefaultMaxResultBytesPerEntry)
	}
	wantEst := entryHeaderBytes + len(entryText) + resultBytes
	if entryEstBytes != wantEst {
		t.Fatalf("entry.estBytes = %d, want exact %d", entryEstBytes, wantEst)
	}

	// Verify MaxResultBytesPerEntry stops before MaxMisspellingsPerEntry when tighter.
	tightSvc := New(&funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			out := make([]spell.Misspelling, 100)
			for i := range out {
				out[i] = spell.Misspelling{Start: 0, End: 1, Word: strings.Repeat("z", 100)} // independent 100B word
			}
			return out
		},
	}, Config{
		Workers:                 1,
		MaxMisspellingsPerEntry: 256,
		MaxResultBytesPerEntry:  512,
	})
	defer tightSvc.Shutdown()
	tightRes := waitForCacheHit(t, tightSvc, "hello badword", "en")
	perItem := misspellingSize + 100
	wantMaxItems := 512 / perItem
	if len(tightRes) != wantMaxItems || cap(tightRes) != len(tightRes) {
		t.Fatalf("tight result len=%d cap=%d, want %d", len(tightRes), cap(tightRes), wantMaxItems)
	}

	// Verify oversized text (> MaxTextBytesPerEntry) is skipped without enqueueing or caching.
	oversized := strings.Repeat("badword ", (DefaultMaxTextBytesPerEntry/8)+10)
	if got, ok := tightSvc.LookupOrSchedule(oversized, "en"); !ok || got != nil {
		t.Fatalf("oversized text returned (%v, %v), want (nil, true)", got, ok)
	}
}

func TestH51_ByteBudgetEnforcementCacheAndPending(t *testing.T) {
	// 1. Cache byte budget: 512 large texts (32 KiB each = 16 MiB) under 4 MiB MaxCacheBytes.
	fastChecker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			return []spell.Misspelling{{Start: 0, End: 5, Word: text[:5]}}
		},
	}
	cacheSvc := New(fastChecker, Config{
		Workers:       1,
		CacheCap:      512,
		MaxCacheBytes: DefaultMaxCacheBytes,
	})
	defer cacheSvc.Shutdown()

	pad := strings.Repeat("a", (32<<10)-16)
	for i := range 512 {
		text := fmt.Sprintf("typo%05d %s", i, pad)
		_ = waitForCacheHit(t, cacheSvc, text, "en")
		st := cacheSvc.Stats()
		if st.CacheBytes > DefaultMaxCacheBytes {
			t.Fatalf("step %d: CacheBytes %d exceeded MaxCacheBytes %d", i, st.CacheBytes, DefaultMaxCacheBytes)
		}
		if st.CurEntries > 512 || st.PrevEntries > 512 {
			t.Fatalf("step %d: generation cap exceeded cur=%d prev=%d", i, st.CurEntries, st.PrevEntries)
		}
	}

	// 2. Pending byte budget: 64+ large texts (64 KiB each) under tight 512 KiB MaxPendingBytes.
	block := make(chan struct{})
	firstEntered := make(chan struct{}, 1)
	blockingChecker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			select {
			case firstEntered <- struct{}{}:
			default:
			}
			select {
			case <-block:
			case <-ctx.Done():
			}
			return nil
		},
	}
	const pendingBudget = 512 << 10
	pendingSvc := New(blockingChecker, Config{
		Workers:         1,
		QueueCap:        64,
		MaxPendingBytes: pendingBudget,
	})
	defer func() {
		close(block)
		pendingSvc.Shutdown()
	}()

	bigPad := strings.Repeat("b", (64<<10)-16)
	_, _ = pendingSvc.LookupOrSchedule(fmt.Sprintf("job%05d %s", 0, bigPad), "en")
	<-firstEntered

	for i := 1; i <= 64; i++ {
		text := fmt.Sprintf("job%05d %s", i, bigPad)
		_, _ = pendingSvc.LookupOrSchedule(text, "en")
		st := pendingSvc.Stats()
		if st.PendingBytes > pendingBudget {
			t.Fatalf("enqueue %d: PendingBytes %d exceeded MaxPendingBytes %d", i, st.PendingBytes, pendingBudget)
		}
		if st.QueuedJobs > 64 {
			t.Fatalf("enqueue %d: QueuedJobs %d exceeded QueueCap 64", i, st.QueuedJobs)
		}
	}
}

func TestH52_TwoGenerationHotHitRetention(t *testing.T) {
	var checks atomic.Int32
	checker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			checks.Add(1)
			return []spell.Misspelling{{Start: 0, End: 3, Word: text[:3]}}
		},
	}
	svc := New(checker, Config{
		Workers:  1,
		CacheCap: 512,
	})
	defer svc.Shutdown()

	hot := "teh hot paragraph that stays warm"
	_ = waitForCacheHit(t, svc, hot, "en")
	for i := 1; i < 512; i++ {
		_ = waitForCacheHit(t, svc, fmt.Sprintf("teh cold item %04d", i), "en")
	}
	// Trigger rotation: 512 entries move from cur -> prev, item 512 enters cur.
	_ = waitForCacheHit(t, svc, "teh trigger rotation 0512", "en")
	before := checks.Load()

	// Touching hot entry must HIT in prev (0 extra checker calls) and promote into cur!
	res, ok := svc.LookupOrSchedule(hot, "en")
	if !ok || len(res) != 1 {
		t.Fatalf("expected hot entry hit in prev, got (%v, %v)", res, ok)
	}
	if checks.Load() != before {
		t.Fatalf("hot entry triggered re-check: before=%d after=%d", before, checks.Load())
	}

	// Fill cur nearly to cap again (510 more items -> total cur=512), then rotate again.
	// Because hot was promoted into cur, it moves to prev and STILL hits!
	for i := 513; i < 1024; i++ {
		_ = waitForCacheHit(t, svc, fmt.Sprintf("teh second wave %04d", i), "en")
	}
	beforeSecond := checks.Load()
	if res2, ok2 := svc.LookupOrSchedule(hot, "en"); !ok2 || len(res2) != 1 {
		t.Fatalf("promoted hot entry evicted too early: (%v, %v)", res2, ok2)
	}
	if checks.Load() != beforeSecond {
		t.Fatalf("promoted hot entry triggered re-check")
	}
}

func TestH52_LearnIgnoreInvalidateCancelsInFlightGeneration(t *testing.T) {
	mock := spell.NewMockChecker(map[string]bool{"hello": true}, nil)
	inFlightStarted := make(chan struct{})
	inFlightSawCancel := make(chan bool, 1)
	var firstCall atomic.Bool
	firstCall.Store(true)

	checker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			if firstCall.CompareAndSwap(true, false) {
				close(inFlightStarted)
				<-ctx.Done()
				inFlightSawCancel <- (ctx.Err() != nil)
				// Deliberately return a stale misspelling even after cancellation;
				// Service MUST NOT store it in the new generation.
				return []spell.Misspelling{{Start: 0, End: 7, Word: "recieve"}}
			}
			return mock.Check(ctx, text, lang)
		},
		learnFn:  mock.Learn,
		ignoreFn: mock.Ignore,
	}

	svc := New(checker, Config{Workers: 1})
	defer svc.Shutdown()

	const sample = "recieve hello"
	if _, ok := svc.LookupOrSchedule(sample, "en"); ok {
		t.Fatal("expected miss")
	}
	<-inFlightStarted

	// Learn invalidates generation and cancels in-flight context.
	if err := svc.Learn("recieve"); err != nil {
		t.Fatal(err)
	}
	select {
	case saw := <-inFlightSawCancel:
		if !saw {
			t.Fatal("in-flight worker did not observe ctx.Err() != nil")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for in-flight check cancellation")
	}

	// Subsequent check in new generation must succeed immediately with 0 misspellings.
	res := waitForCacheHit(t, svc, sample, "en")
	if len(res) != 0 {
		t.Fatalf("expected 0 misspellings after Learn+Invalidate, got %+v", res)
	}

	// Also verify Ignore invalidation flow.
	const sample2 = "helloo hello"
	if res2 := waitForCacheHit(t, svc, sample2, "en"); len(res2) != 1 {
		t.Fatalf("expected 1 misspelling before Ignore, got %+v", res2)
	}
	svc.Ignore("helloo")
	if res3 := waitForCacheHit(t, svc, sample2, "en"); len(res3) != 0 {
		t.Fatalf("expected 0 misspellings after Ignore, got %+v", res3)
	}
}

func TestH52_ConcurrentInterleavingRaceAndDeadlockFree(t *testing.T) {
	mock := spell.NewMockChecker(map[string]bool{"valid": true, "word": true}, nil)
	var svc *Service
	var readyCalls atomic.Int32
	svc = New(mock, Config{
		Workers:         2,
		QueueCap:        16,
		CacheCap:        32,
		MaxCacheBytes:   8 << 10,
		MaxPendingBytes: 8 << 10,
		OnReady: func() {
			readyCalls.Add(1)
			// Re-entering svc inside OnReady would immediately deadlock if mu were held.
			_ = svc.Stats()
		},
	})

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 80 {
				txt := fmt.Sprintf("valid wrd%d word %d", id, i%40)
				_, _ = svc.LookupOrSchedule(txt, "en")
				if i%17 == 0 {
					svc.Invalidate()
				}
				if i%23 == 0 {
					svc.ScheduleDebounce()
					_ = svc.IsDebouncing()
				}
				if i%11 == 0 {
					key := UnderlineCacheKey{DocID: id, BlockIdx: i % 5, VisibleHash: svc.HashText(txt), VisibleLen: len(txt), Seq: svc.Seq()}
					svc.StoreUnderlineRects(key, txt, []UnderlineRect{{X: 1, Y: 2, Width: 10, Height: 12}})
					_, _ = svc.LookupUnderlineRects(key, txt)
				}
				st := svc.Stats()
				if st.CacheBytes > 8<<10 {
					t.Errorf("CacheBytes %d > 8KiB", st.CacheBytes)
				}
				if st.PendingBytes > 8<<10 {
					t.Errorf("PendingBytes %d > 8KiB", st.PendingBytes)
				}
			}
		}(g)
	}
	wg.Wait()
	svc.Shutdown()
	svc.Shutdown() // idempotent
}

func TestH53_ShutdownCancelsBlockingCheckerPromptly(t *testing.T) {
	entered := make(chan struct{})
	checker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			close(entered)
			<-ctx.Done()
			return nil
		},
	}
	svc := New(checker, Config{Workers: 1})
	_, _ = svc.LookupOrSchedule("teh blocking test", "en")
	<-entered

	start := time.Now()
	svc.Shutdown()
	elapsed := time.Since(start)
	if elapsed > 100*time.Millisecond {
		t.Fatalf("Shutdown took %v, want < 100ms", elapsed)
	}
	if !svc.Stats().Closed {
		t.Fatal("expected Closed == true after Shutdown")
	}
}

func TestWorkerPanicRecoveryOutsideLock(t *testing.T) {
	var shouldPanic atomic.Bool
	shouldPanic.Store(true)
	panicCh := make(chan string, 1)

	var svc *Service
	checker := &funcChecker{
		available: true,
		checkFn: func(ctx context.Context, text, lang string) []spell.Misspelling {
			if shouldPanic.CompareAndSwap(true, false) {
				panic("boom")
			}
			return []spell.Misspelling{{Start: 0, End: 3, Word: text[:3]}}
		},
	}
	svc = New(checker, Config{
		Workers: 1,
		OnPanic: func(name string, val any, stack []byte) {
			// Re-entering svc.Stats() verifies mu is NOT held during OnPanic.
			_ = svc.Stats()
			panicCh <- fmt.Sprintf("%s:%v:%d", name, val, len(stack))
		},
	})
	defer svc.Shutdown()

	_, _ = svc.LookupOrSchedule("teh panic trigger", "en")
	select {
	case msg := <-panicCh:
		if !strings.HasPrefix(msg, "spell.check:boom:") {
			t.Fatalf("unexpected panic report: %s", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for OnPanic")
	}

	// Worker must still be alive and handle subsequent checks cleanly.
	res := waitForCacheHit(t, svc, "teh after panic", "en")
	if len(res) != 1 || res[0].Word != "teh" {
		t.Fatalf("post-panic check failed: %+v", res)
	}
}

func TestUnderlineRectCacheExactMatchAndInvalidation(t *testing.T) {
	svc := New(spell.NewMockChecker(nil, nil), Config{
		HashFunc: func(string) uint64 { return 777 },
	})
	defer svc.Shutdown()

	key := UnderlineCacheKey{
		DocID:       1,
		BlockIdx:    2,
		VisibleHash: svc.HashText("hello wrld"),
		VisibleLen:  len("hello wrld"),
		WidthBits:   100,
		HeightBits:  20,
		FontGen:     1,
		Seq:         svc.Seq(),
	}
	svc.StoreUnderlineRects(key, "hello wrld", []UnderlineRect{{X: 10, Y: 2, Width: 30, Height: 14}})

	rects, ok := svc.LookupUnderlineRects(key, "hello wrld")
	if !ok || len(rects) != 1 || rects[0].Width != 30 {
		t.Fatalf("expected underline cache hit, got (%+v, %v)", rects, ok)
	}
	// Same key (forced hash collision + same len) but different text snapshot MUST miss.
	if _, ok := svc.LookupUnderlineRects(key, "hello wxxx"); ok {
		t.Fatal("underline cache matched mismatched visible text snapshot")
	}
	svc.Invalidate()
	if _, ok := svc.LookupUnderlineRects(key, "hello wrld"); ok {
		t.Fatal("underline cache should be cleared after Invalidate")
	}
}
