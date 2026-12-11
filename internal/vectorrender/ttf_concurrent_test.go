package vectorrender_test

import (
	"markstack/internal/exportpdf"
	"markstack/internal/vectorrender"
	"sync"
	"testing"
	"time"
)

func TestConcurrentFallbackUsersWaitForFirstFont(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	vectorrender.SetFallbackFontLoader(func() ([]byte, error) { close(started); <-release; return exportpdf.BundledFont() })
	defer vectorrender.SetFallbackFontLoader(exportpdf.BundledFont)
	first, second := make(chan float64, 1), make(chan float64, 1)
	go func() { first <- vectorrender.MeasureTextWidth("iiii 中文", 14) }()
	<-started
	go func() { second <- vectorrender.MeasureTextWidth("iiii 中文", 14) }()
	select {
	case width := <-second:
		unblock()
		<-first
		t.Fatalf("concurrent caller saw uninitialized font: width=%v", width)
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	if a, b := <-first, <-second; a != b || a <= 0 {
		t.Fatalf("font widths diverged: %v vs %v", a, b)
	}
}
