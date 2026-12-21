package remotemedia

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"markstack/internal/imagecodec"
)

func tinyPNG(t *testing.T, value uint8) []byte {
	t.Helper()
	var buffer bytes.Buffer
	picture := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	picture.SetNRGBA(0, 0, color.NRGBA{R: value, A: 255})
	if err := png.Encode(&buffer, picture); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func privateCacheDir(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal(err)
	}
	return directory
}

func waitResult(t *testing.T, cache *Cache, raw string, want State) Result {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		result := cache.Lookup(raw)
		if result.State == want {
			return result
		}
		select {
		case <-deadline.C:
			t.Fatalf("%s: got state %v (%v), want %v", raw, result.State, result.Err, want)
		case <-tick.C:
		}
	}
}

func TestCacheExplicitRequestOfflineHitAndIntegrity(t *testing.T) {
	directory := privateCacheDir(t)
	data := tinyPNG(t, 192)
	var calls atomic.Int32
	cache, err := openWith(directory, nil, func(ctx context.Context, raw string) ([]byte, error) {
		calls.Add(1)
		return data, nil
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	const target = "https://images.example/photo.png?token=signed"
	if result := cache.Lookup(target); result.State != Missing || calls.Load() != 0 {
		t.Fatalf("lookup fetched without consent: %+v calls=%d", result, calls.Load())
	}
	cache.Request(target, false)
	result := waitResult(t, cache, target, Ready)
	if result.Pixels.Width != 2 || result.Pixels.Pix[2] != 192 || calls.Load() != 1 {
		t.Fatalf("wrong decoded image: %+v calls=%d", result.Pixels, calls.Load())
	}
	cache.Close()
	cache, err = openWith(directory, nil, func(context.Context, string) ([]byte, error) {
		calls.Add(1)
		return nil, errors.New("offline")
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	cache.Request(target, false)
	waitResult(t, cache, target, Ready)
	if calls.Load() != 1 {
		t.Fatal("valid disk hit went online")
	}
	cached, err := cache.ReadCached(target)
	if err != nil || !bytes.Equal(cached, data) {
		t.Fatalf("offline export cache: %v", err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(target)))
	if err := os.WriteFile(filepath.Join(directory, key+".img"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.ReadCached(target); !errors.Is(err, ErrNotCached) {
		t.Fatalf("corrupt bytes returned: %v", err)
	}
}

func TestCacheOfflineLookupNeverFetchesAndCanEscalate(t *testing.T) {
	var calls atomic.Int32
	data := tinyPNG(t, 72)
	cache, err := openWith(privateCacheDir(t), nil, func(context.Context, string) ([]byte, error) { calls.Add(1); return data, nil }, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	const raw = "https://images.example/consent.png"
	cache.RequestCached(raw)
	waitResult(t, cache, raw, Missing)
	if calls.Load() != 0 {
		t.Fatal("offline lookup fetched")
	}
	cache.Request(raw, false)
	waitResult(t, cache, raw, Ready)
	if calls.Load() != 1 {
		t.Fatalf("explicit load calls=%d", calls.Load())
	}
}

func TestCachePixelEvictionDoesNotStartAnAutomaticDecodeLoop(t *testing.T) {
	data := tinyPNG(t, 72)
	limits := defaultLimits
	limits.pixelBytes = 16
	cache, err := openWith(privateCacheDir(t), nil, func(context.Context, string) ([]byte, error) { return data, nil }, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	const first = "https://images.example/first.png"
	const second = "https://images.example/second.png"
	cache.Request(first, false)
	waitResult(t, cache, first, Ready)
	cache.Request(second, false)
	waitResult(t, cache, second, Ready)
	if result := cache.RequestCached(first); result.State != Cached || len(result.Pixels.Pix) != 0 {
		t.Fatalf("evicted pixels auto-requeued: %+v", result)
	}
	cache.Request(first, true)
	waitResult(t, cache, first, Ready)
}

func TestCacheFailureRequiresRetryAndCloseCancels(t *testing.T) {
	var calls atomic.Int32
	data := tinyPNG(t, 100)
	started := make(chan struct{}, 1)
	cache, err := openWith(privateCacheDir(t), nil, func(ctx context.Context, raw string) ([]byte, error) {
		switch calls.Add(1) {
		case 1:
			return nil, errors.New("offline")
		case 2:
			return data, nil
		default:
			started <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	const target = "https://images.example/retry.png"
	cache.Request(target, false)
	waitResult(t, cache, target, Failed)
	cache.Request(target, false)
	if calls.Load() != 1 {
		t.Fatal("failed entry retried automatically")
	}
	cache.Request(target, true)
	waitResult(t, cache, target, Ready)
	cache.Request("https://images.example/slow.png", false)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start")
	}
	closed := make(chan struct{})
	go func() { cache.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("close did not cancel workers")
	}
}

func TestCacheHardConcurrencyIndexAndDiskBudgets(t *testing.T) {
	data := tinyPNG(t, 88)
	var active, maximum atomic.Int32
	gate := make(chan struct{})
	limits := defaultLimits
	limits.entries = 8
	limits.diskBytes = int64(len(data) * 2)
	cache, err := openWith(privateCacheDir(t), nil, func(ctx context.Context, raw string) ([]byte, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := maximum.Load(); n > old && !maximum.CompareAndSwap(old, n); old = maximum.Load() {
		}
		select {
		case <-gate:
			return data, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	for index := 0; index < 9; index++ {
		result := cache.Request(fmt.Sprintf("https://images.example/%d.png", index), false)
		if index == 8 && !errors.Is(result.Err, ErrQueueFull) {
			t.Fatalf("index overflow accepted: %+v", result)
		}
	}
	close(gate)
	waitResult(t, cache, "https://images.example/7.png", Ready)
	if maximum.Load() > 4 {
		t.Fatalf("concurrency %d", maximum.Load())
	}
	cache.diskMu.Lock()
	defer cache.diskMu.Unlock()
	if cache.diskBytes > limits.diskBytes || len(cache.disk) > 2 {
		t.Fatalf("disk bounds: bytes=%d entries=%d", cache.diskBytes, len(cache.disk))
	}
}

func TestCacheRejectsSymlinkAndCorruptStartupEntries(t *testing.T) {
	directory := privateCacheDir(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte("https://images.example/a.png")))
	if err := os.Symlink(outside, filepath.Join(directory, key+".img")); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(directory, key+".json"), []byte(`{"size":7,"digest":"bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cache, err := Open(directory, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	<-cache.initialized
	if _, err := os.Lstat(filepath.Join(directory, key+".img")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corruption retained: %v", err)
	}
	if got, err := os.ReadFile(outside); err != nil || string(got) != "private" {
		t.Fatal("symlink target changed")
	}
}

func TestCacheStartupScanUsesProbeHeaderAndRemovesTamperedEntries(t *testing.T) {
	directory := privateCacheDir(t)
	const count = 20
	urls := make([]string, count)
	payloads := make([][]byte, count)

	// Populate 20 cached entries on disk.
	seedCache, err := openWith(directory, nil, func(ctx context.Context, raw string) ([]byte, error) {
		for i, u := range urls {
			if u == raw {
				return payloads[i], nil
			}
		}
		return nil, errors.New("unexpected url")
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	for i := range count {
		urls[i] = fmt.Sprintf("https://images.example/pic-%02d.png", i)
		payloads[i] = tinyPNG(t, byte(i*11+5))
		seedCache.Request(urls[i], false)
	}
	for _, u := range urls {
		waitResult(t, seedCache, u, Ready)
	}
	seedCache.Close()

	// Tamper with one cached image's bytes so its SHA-256 no longer matches metadata.
	tamperedURL := urls[count-1]
	tamperedKey, _, err := imageKey(tamperedURL)
	if err != nil {
		t.Fatal(err)
	}
	tamperedBytes := bytes.Clone(payloads[count-1])
	tamperedBytes[len(tamperedBytes)-1] ^= 0xff
	if err := os.WriteFile(filepath.Join(directory, tamperedKey+".img"), tamperedBytes, 0600); err != nil {
		t.Fatal(err)
	}

	// Restart cache and verify scan() calls ProbeHeader (20 entries) and 0 full Decodes.
	var probeCalls, decodeCalls, decodePixelCalls atomic.Int32
	restarted, err := openWithHooks(directory, nil, func(context.Context, string) ([]byte, error) {
		return nil, errors.New("offline")
	}, defaultLimits, cacheHooks{
		probeHeader: func(data []byte) error {
			probeCalls.Add(1)
			return imagecodec.ProbeHeader(data)
		},
		decodeImage: func(data []byte) (image.Image, string, error) {
			decodeCalls.Add(1)
			return imagecodec.Decode(data)
		},
		decodePixels: func(data []byte) (imagecodec.Pixels, string, error) {
			decodePixelCalls.Add(1)
			return imagecodec.DecodePixels(data)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	<-restarted.initialized

	if got := decodeCalls.Load(); got != 0 {
		t.Fatalf("scan() performed %d full imagecodec.Decode calls, want 0", got)
	}
	if got := decodePixelCalls.Load(); got != 0 {
		t.Fatalf("scan() performed %d imagecodec.DecodePixels calls, want 0", got)
	}
	if got := probeCalls.Load(); got != count-1 {
		t.Fatalf("scan() performed %d ProbeHeader calls, want %d (tampered entry rejected by SHA-256 first)", got, count-1)
	}
	if _, err := os.Lstat(filepath.Join(directory, tamperedKey+".img")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tampered image was not evicted during scan: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(directory, tamperedKey+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tampered metadata was not evicted during scan: %v", err)
	}
	restarted.diskMu.Lock()
	kept := len(restarted.disk)
	restarted.diskMu.Unlock()
	if kept != count-1 {
		t.Fatalf("got %d valid cached entries after scan, want %d", kept, count-1)
	}
}

func TestCacheReadDiskZeroFsyncAndFlushesAccessOnCloseOrInterval(t *testing.T) {
	directory := privateCacheDir(t)
	data := tinyPNG(t, 123)
	const target = "https://images.example/hot.png"
	key, _, err := imageKey(target)
	if err != nil {
		t.Fatal(err)
	}

	var clock atomic.Int64
	baseTime := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock.Store(baseTime.UnixNano())
	fakeNow := func() time.Time { return time.Unix(0, clock.Load()) }

	cache, err := openWithHooks(directory, nil, func(context.Context, string) ([]byte, error) {
		return data, nil
	}, defaultLimits, cacheHooks{now: fakeNow})
	if err != nil {
		t.Fatal(err)
	}
	cache.Request(target, false)
	waitResult(t, cache, target, Ready)

	// Record initial persisted Accessed timestamp and atomicWrite baseline.
	readMeta := func() diskEntry {
		raw, err := os.ReadFile(filepath.Join(directory, key+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var meta diskEntry
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		return meta
	}
	initialMeta := readMeta()
	writesBefore := cache.atomicWrites.Load()

	// 10 consecutive readDisk hits within 60s must perform 0 atomicWrite/fsync calls.
	for i := 1; i <= 10; i++ {
		clock.Store(baseTime.Add(time.Duration(i) * time.Second).UnixNano())
		got, err := cache.readDisk(key)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("readDisk hit %d failed: %v", i, err)
		}
	}
	if delta := cache.atomicWrites.Load() - writesBefore; delta != 0 {
		t.Fatalf("10 readDisk hits triggered %d atomicWrites, want 0", delta)
	}
	// Disk metadata should still have the initial timestamp until flushed.
	if onDisk := readMeta(); onDisk.Accessed != initialMeta.Accessed {
		t.Fatalf("metadata written eagerly on readDisk: got %d want %d", onDisk.Accessed, initialMeta.Accessed)
	}
	wantCloseAccessed := baseTime.Add(10 * time.Second).UnixNano()

	// Closing the cache must flush dirty LRU Accessed timestamps to disk.
	cache.Close()
	if afterClose := readMeta(); afterClose.Accessed != wantCloseAccessed {
		t.Fatalf("Close() did not flush Accessed: got %d want %d", afterClose.Accessed, wantCloseAccessed)
	}

	// Re-open and verify periodic >=60s batch flush also persists metadata.
	clock.Store(baseTime.Add(20 * time.Second).UnixNano())
	reopened, err := openWithHooks(directory, nil, func(context.Context, string) ([]byte, error) {
		return nil, errors.New("offline")
	}, defaultLimits, cacheHooks{now: fakeNow})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	<-reopened.initialized

	writesBefore = reopened.atomicWrites.Load()
	clock.Store(baseTime.Add(79 * time.Second).UnixNano()) // 59s since open: no flush yet
	if _, err := reopened.readDisk(key); err != nil {
		t.Fatal(err)
	}
	if delta := reopened.atomicWrites.Load() - writesBefore; delta != 0 {
		t.Fatalf("readDisk at 59s triggered %d atomicWrites, want 0", delta)
	}
	clock.Store(baseTime.Add(80 * time.Second).UnixNano()) // 60s since open: triggers batch flush
	if _, err := reopened.readDisk(key); err != nil {
		t.Fatal(err)
	}
	if delta := reopened.atomicWrites.Load() - writesBefore; delta != 1 {
		t.Fatalf("readDisk at 60s triggered %d atomicWrites, want 1", delta)
	}
	if flushed := readMeta(); flushed.Accessed != baseTime.Add(80*time.Second).UnixNano() {
		t.Fatalf("60s batch flush wrote wrong Accessed: got %d want %d", flushed.Accessed, baseTime.Add(80*time.Second).UnixNano())
	}
}

func TestCacheDecodeFailureOnLoadEvictsCorruptDiskEntry(t *testing.T) {
	directory := privateCacheDir(t)
	// Craft a PNG with a valid IHDR header (passes ProbeHeader) but corrupted IDAT stream.
	valid := tinyPNG(t, 42)
	corrupt := bytes.Clone(valid)
	// Corrupt bytes near the end of IDAT payload (after the 33-byte signature+IHDR).
	if len(corrupt) <= 45 {
		t.Fatalf("unexpected tinyPNG size %d", len(corrupt))
	}
	corrupt[45] ^= 0xff
	const target = "https://images.example/bad-idat.png"
	key, _, err := imageKey(target)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(diskEntry{
		Size:     int64(len(corrupt)),
		Digest:   fmt.Sprintf("%x", sha256.Sum256(corrupt)),
		Accessed: time.Now().UnixNano(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, key+".img"), corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, key+".json"), meta, 0600); err != nil {
		t.Fatal(err)
	}

	cache, err := openWith(directory, nil, func(context.Context, string) ([]byte, error) {
		return nil, errors.New("offline")
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	<-cache.initialized

	// ProbeHeader accepted the header on startup; decoding on Request must evict the broken disk file.
	cache.Request(target, false)
	waitResult(t, cache, target, Failed)
	if _, err := os.Lstat(filepath.Join(directory, key+".img")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corrupt image retained after decode failure: %v", err)
	}
}

func TestImageCodecProbeHeaderValidation(t *testing.T) {
	if err := imagecodec.ProbeHeader(tinyPNG(t, 99)); err != nil {
		t.Fatalf("ProbeHeader rejected valid PNG: %v", err)
	}
	goodSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><rect width="32" height="32" fill="#000"/></svg>`)
	if err := imagecodec.ProbeHeader(goodSVG); err != nil {
		t.Fatalf("ProbeHeader rejected valid static SVG: %v", err)
	}
	badSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><script>alert(1)</script></svg>`)
	if !errors.Is(imagecodec.ProbeHeader(badSVG), imagecodec.ErrUnsafeSVG) {
		t.Fatalf("ProbeHeader did not reject unsafe SVG: %v", imagecodec.ProbeHeader(badSVG))
	}
	if err := imagecodec.ProbeHeader([]byte("not an image")); err == nil {
		t.Fatal("ProbeHeader accepted arbitrary non-image bytes")
	}
}

func TestCachedMetaUsesMemoryOnlyWithoutDiskReads(t *testing.T) {
	directory := privateCacheDir(t)
	data := tinyPNG(t, 133)
	cache, err := openWith(directory, nil, func(context.Context, string) ([]byte, error) {
		return data, nil
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	const target = "https://images.example/meta.png"
	if digest, size, ok := cache.CachedMeta(target); ok || digest != "" || size != 0 {
		t.Fatalf("uncached meta = %q %d %v", digest, size, ok)
	}
	cache.Request(target, false)
	waitResult(t, cache, target, Ready)
	digest, size, ok := cache.CachedMeta(target)
	if !ok || size != int64(len(data)) || len(digest) != 64 {
		t.Fatalf("cached meta = %q %d %v", digest, size, ok)
	}
	// Corrupt the on-disk image after the in-memory index is built: CachedMeta
	// must still return the verified memory metadata without reading disk.
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(target)))
	if err := os.WriteFile(filepath.Join(directory, key+".img"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if digest2, size2, ok2 := cache.CachedMeta(target); !ok2 || digest2 != digest || size2 != size {
		t.Fatalf("CachedMeta read disk: %q %d %v", digest2, size2, ok2)
	}
	cache.Close()
	if _, _, ok := cache.CachedMeta(target); ok {
		t.Fatal("closed cache returned metadata")
	}
}
