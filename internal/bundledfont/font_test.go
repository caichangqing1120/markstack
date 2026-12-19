package bundledfont

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"testing"
)

func TestLoadConcurrentSingletonAndChecksum(t *testing.T) {
	const workers = 32
	results := make([][]byte, workers)
	errs := make([]error, workers)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = Load()
		}(i)
	}
	close(start)
	wg.Wait()

	if calls := decodeCalls.Load(); calls != 1 {
		t.Fatalf("bundled font decoded %d times, want 1", calls)
	}

	first := results[0]
	if errs[0] != nil || len(first) == 0 {
		t.Fatalf("first Load() failed: len=%d err=%v", len(first), errs[0])
	}
	sum := sha256.Sum256(first)
	if actual := hex.EncodeToString(sum[:]); actual != Digest {
		t.Fatalf("bundled font SHA-256 = %s, want %s", actual, Digest)
	}
	for i := 1; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d Load() err = %v", i, errs[i])
		}
		if len(results[i]) != len(first) || &results[i][0] != &first[0] {
			t.Fatalf("worker %d did not receive shared read-only singleton slice", i)
		}
	}

	license := License()
	if !strings.Contains(license, "SIL OPEN FONT LICENSE Version 1.1") {
		t.Fatalf("incomplete license notice: %q", license)
	}
}
