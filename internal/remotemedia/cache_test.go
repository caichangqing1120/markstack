package remotemedia

import (
	"bytes"
	"context"
	"crypto/sha256"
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
