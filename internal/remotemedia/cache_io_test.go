package remotemedia

import (
	"bytes"
	"context"
	"testing"
)

func TestCacheReadHookCountsReadCachedAndNotCachedMeta(t *testing.T) {
	directory := privateCacheDir(t)
	data := tinyPNG(t, 128)
	cache, err := openWith(directory, nil, func(context.Context, string) ([]byte, error) {
		return data, nil
	}, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	const target = "https://images.example/hook.png"
	cache.Request(target, false)
	waitResult(t, cache, target, Ready)

	reads, total := 0, 0
	CacheReadHook = func(bytesRead int) {
		reads++
		total += bytesRead
	}
	t.Cleanup(func() { CacheReadHook = nil })
	if _, _, ok := cache.CachedMeta(target); !ok || reads != 0 || total != 0 {
		t.Fatalf("CachedMeta performed disk reads: ok=%v reads=%d bytes=%d", ok, reads, total)
	}
	got, err := cache.ReadCached(target)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("ReadCached failed: %v", err)
	}
	if reads != 1 || total != len(data) {
		t.Fatalf("ReadCached counters: reads=%d bytes=%d, want 1/%d", reads, total, len(data))
	}
}
