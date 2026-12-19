package spell

import (
	"strings"
	"testing"
)

func TestCStringToGoScansByteByByteWithoutOversizedSliceAssumption(t *testing.T) {
	if got := cStringToGo(nil); got != "" {
		t.Fatalf("cStringToGo(nil) = %q, want empty", got)
	}

	// Single-byte allocation (1 << 128): under -race / -d=checkptr, an
	// unsafe.Slice(p, 128) implementation would fail checkptr validation.
	empty := [1]byte{0}
	if got := cStringToGo(&empty[0]); got != "" {
		t.Fatalf("empty C string = %q, want empty", got)
	}

	short := [4]byte{'c', 'a', 't', 0}
	if got := cStringToGo(&short[0]); got != "cat" {
		t.Fatalf("short C string = %q, want %q", got, "cat")
	}

	utf8Bytes := append([]byte("café中文"), 0)
	if got := cStringToGo(&utf8Bytes[0]); got != "café中文" {
		t.Fatalf("utf8 C string = %q, want %q", got, "café中文")
	}

	// Trailing bytes after the first NUL must never be read or returned.
	withTail := [8]byte{'o', 'k', 0, 'x', 'y', 'z', '!', 0}
	if got := cStringToGo(&withTail[0]); got != "ok" {
		t.Fatalf("NUL-terminated string with tail = %q, want %q", got, "ok")
	}

	// Non-NUL-terminated buffer is safely bounded by maxCStringBytes.
	var unterminated [maxCStringBytes + 16]byte
	for i := range unterminated {
		unterminated[i] = 'a'
	}
	got := cStringToGo(&unterminated[0])
	want := strings.Repeat("a", maxCStringBytes)
	if got != want {
		t.Fatalf("unterminated len=%d, want %d", len(got), len(want))
	}

	// Custom maxLen bounds including <= 0 and > maxCStringBytes.
	if got := cStringToGoMax(&short[0], 0); got != "" {
		t.Fatalf("maxLen=0 got %q, want empty", got)
	}
	if got := cStringToGoMax(&short[0], -5); got != "" {
		t.Fatalf("maxLen=-5 got %q, want empty", got)
	}
	if got := cStringToGoMax(&short[0], 2); got != "ca" {
		t.Fatalf("maxLen=2 got %q, want %q", got, "ca")
	}
	longBuf := append([]byte(strings.Repeat("b", maxCStringBytes+12)), 0)
	if got := cStringToGoMax(&longBuf[0], maxCStringBytes+20); len(got) != maxCStringBytes+12 {
		t.Fatalf("maxLen>default got len=%d, want %d", len(got), maxCStringBytes+12)
	}
}
