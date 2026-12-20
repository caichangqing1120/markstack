package mediadecode

import (
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"sync"

	"sync/atomic"
	"testing"
	"time"

	"markstack/internal/imagecodec"
)

func TestH80PriorityPromotionDedupAndBounds(t *testing.T) {
	gate := make(chan struct{})
	started := make(chan string, 16)
	var active, peak atomic.Int32
	p := New(Options{Workers: 2, MaxQueue: 3, Decode: func(data []byte) (imagecodec.Pixels, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		label := string(data[bytes.LastIndexByte(data, '\n')+1:])
		started <- label
		if label == "a" || label == "b" {
			<-gate
		}
		return imagecodec.Pixels{}, nil
	}, ReadFile: func(k JobKey) ([]byte, error) {
		var b bytes.Buffer
		png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
		return append(b.Bytes(), []byte("\n"+k.CleanPath)...), nil
	}})
	defer p.Close()
	var callbacks atomic.Int32
	cb := func(Result) { callbacks.Add(1) }
	p.Submit(JobKey{CleanPath: "a"}, PriorityViewport, 0, cb)
	<-started
	p.Submit(JobKey{CleanPath: "b"}, PriorityViewport, 1, cb)
	<-started
	for i, s := range []string{"old", "promote", "last"} {
		p.Submit(JobKey{CleanPath: s}, PriorityPrefetch, uint64(i+2), cb)
	}
	p.Submit(JobKey{CleanPath: "promote"}, PriorityViewport, 10, cb)
	p.Submit(JobKey{CleanPath: "new"}, PriorityPrefetch, 11, cb)
	if s := p.Stats(); s.Queued != 3 || s.Promoted != 1 || s.Evicted != 1 {
		t.Fatalf("stats %+v", s)
	}
	if p.WaitIdle(time.Millisecond) {
		t.Fatal("busy pool reported idle")
	}
	close(gate)
	if got := <-started; got != "promote" {
		t.Fatalf("promotion started %q", got)
	}
	if !p.WaitIdle(time.Second) {
		t.Fatal("not idle")
	}
	if peak.Load() > 2 || callbacks.Load() != 7 {
		t.Fatalf("peak=%d callbacks=%d", peak.Load(), callbacks.Load())
	}
	p.Close()
	p.Close()
	if p.Submit(JobKey{}, PriorityViewport, 0, cb) {
		t.Fatal("closed pool accepted job")
	}
}

func TestH80DecodeFormatsErrorsAndBudget(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 3)))
	data := [][]byte{buf.Bytes(), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="3"><rect width="4" height="3" fill="red"/></svg>`), []byte("bad")}
	p := New(Options{Workers: 2, MaxInFlightBytes: 1 << 20, ReadFile: func(k JobKey) ([]byte, error) { var i int; fmt.Sscan(k.CleanPath, &i); return data[i], nil }})
	defer p.Close()
	results := make(chan Result, 3)
	for i := range data {
		p.Submit(JobKey{CleanPath: fmt.Sprint(i)}, PriorityViewport, uint64(i), func(r Result) { results <- r })
	}
	if !p.WaitIdle(2 * time.Second) {
		t.Fatal("oversized single job deadlocked")
	}
	for range data {
		r := <-results
		if r.Key.CleanPath == "2" {
			if r.Err == nil {
				t.Fatal("bad file decoded")
			}
		} else if r.Err != nil || r.Pixels.Width != 4 || r.Pixels.Height != 3 || r.Digest == [32]byte{} {
			t.Fatalf("result %+v", r)
		}
	}
	if p.Stats().InFlightBytes != 0 {
		t.Fatal("reservation leaked")
	}
}

func TestH80ViewBoxOnlySVGDecodesWithinBudget(t *testing.T) {
	cases := map[string]struct {
		data        string
		width, high int
	}{
		"viewbox-only": {
			data:  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 420 210"><rect width="420" height="210" fill="red"/></svg>`,
			width: 420, high: 210,
		},
		"width-with-viewbox": {
			data:  `<svg xmlns="http://www.w3.org/2000/svg" width="420" viewBox="0 0 420 210"><rect width="420" height="210" fill="red"/></svg>`,
			width: 420, high: 210,
		},
		"height-with-viewbox": {
			data:  `<svg xmlns="http://www.w3.org/2000/svg" height="210" viewBox="0 0 420 210"><rect width="420" height="210" fill="red"/></svg>`,
			width: 420, high: 210,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			data := []byte(tc.data)
			p := New(Options{Workers: 1, ReadFile: func(JobKey) ([]byte, error) { return data, nil }})
			defer p.Close()
			results := make(chan Result, 1)
			p.Submit(JobKey{CleanPath: name + ".svg"}, PriorityViewport, 0, func(r Result) { results <- r })
			if !p.WaitIdle(3 * time.Second) {
				t.Fatal("svg decode did not finish")
			}
			r := <-results
			if r.Err != nil || r.Pixels.Width != tc.width || r.Pixels.Height != tc.high || len(r.Pixels.Pix) != tc.width*tc.high*4 {
				t.Fatalf("result err=%v pixels=%dx%d", r.Err, r.Pixels.Width, r.Pixels.Height)
			}
			s := p.Stats()
			if s.InFlightBytes != 0 {
				t.Fatalf("reservation leaked: %d", s.InFlightBytes)
			}
			wantReserved := int64(tc.width)*int64(tc.high)*12 + int64(len(data))
			if s.PeakBytes < wantReserved || s.PeakBytes > 128<<20 {
				t.Fatalf("peak reservation %d outside expected %d..128MiB", s.PeakBytes, wantReserved)
			}
		})
	}
}

func TestH80SingleJobCannotExceedInFlightBudget(t *testing.T) {
	// A valid 8192x2929 static SVG reserves ~275MiB of pixels, above the 128MiB cap.
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8192" height="2929"></svg>`)
	// A 6000x4000 PNG header reserves 288MB of pixels via image.DecodeConfig.
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	pngHeader = append(pngHeader, 0, 0, 0x17, 0x70, 0, 0, 0x0f, 0xa0, 8, 2, 0, 0, 0)
	ihdr := pngHeader[12:]
	crc := crc32.ChecksumIEEE(ihdr)
	pngHeader = append(pngHeader, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	for name, data := range map[string][]byte{"huge.svg": svg, "huge.png": pngHeader} {
		t.Run(name, func(t *testing.T) {
			p := New(Options{Workers: 1, ReadFile: func(JobKey) ([]byte, error) { return data, nil }})
			defer p.Close()
			results := make(chan Result, 1)
			p.Submit(JobKey{CleanPath: name}, PriorityViewport, 0, func(r Result) { results <- r })
			if !p.WaitIdle(2 * time.Second) {
				t.Fatal("oversized single job deadlocked")
			}
			r := <-results
			if !errors.Is(r.Err, ErrBudgetExceeded) {
				t.Fatalf("err = %v, want ErrBudgetExceeded", r.Err)
			}
			s := p.Stats()
			if s.InFlightBytes != 0 {
				t.Fatalf("reservation leaked: %d", s.InFlightBytes)
			}
			if s.PeakBytes > 128<<20 {
				t.Fatalf("peak %d exceeded 128MiB cap", s.PeakBytes)
			}
		})
	}
}

func TestH80InFlightBudgetWaitsAndNeverOverruns(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 32, 32)))
	base := buf.Bytes()
	// One job fits (20MiB read reservation plus ~12KiB of data and pixels); two do not.
	const budget = 20<<20 + 1024
	gates := []chan struct{}{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}
	started := make(chan int, 4)
	var active, peak atomic.Int32
	p := New(Options{Workers: 2, MaxInFlightBytes: budget,
		ReadFile: func(k JobKey) ([]byte, error) {
			var id int
			fmt.Sscan(k.CleanPath, &id)
			return append(append([]byte(nil), base...), byte(id)), nil
		},
		Decode: func(raw []byte) (imagecodec.Pixels, error) {
			id := int(raw[len(raw)-1])
			n := active.Add(1)
			defer active.Add(-1)
			for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
			}
			started <- id
			<-gates[id]
			return imagecodec.Pixels{Width: 4, Height: 3}, nil
		}})
	defer p.Close()
	results := make(chan Result, 4)
	for i := range 4 {
		p.Submit(JobKey{CleanPath: fmt.Sprint(i)}, PriorityViewport, uint64(3-i), func(r Result) { results <- r })
	}
	seen := map[int]bool{}
	for range 4 {
		var id int
		select {
		case id = <-started:
		case <-time.After(2 * time.Second):
			t.Fatalf("decode never started; seen=%v", seen)
		}
		if seen[id] {
			t.Fatalf("decode %d started twice", id)
		}
		seen[id] = true
		select {
		case extra := <-started:
			t.Fatalf("decode %d started while budget was reserved", extra)
		case <-time.After(30 * time.Millisecond):
		}
		if s := p.Stats(); s.InFlightBytes > budget || s.PeakBytes > budget {
			t.Fatalf("in-flight %d peak %d exceeded budget %d", s.InFlightBytes, s.PeakBytes, budget)
		}
		close(gates[id])
	}
	if !p.WaitIdle(3 * time.Second) {
		t.Fatal("budget waiters did not finish")
	}
	for range 4 {
		if r := <-results; r.Err != nil {
			t.Fatalf("result error: %v", r.Err)
		}
	}
	if s := p.Stats(); s.InFlightBytes != 0 || s.PeakBytes > budget || peak.Load() != 1 {
		t.Fatalf("leak or overrun: %+v peakActive=%d", s, peak.Load())
	}
}

func TestH80ConcurrentSubmitAndClose(t *testing.T) {
	p := New(Options{ReadFile: func(JobKey) ([]byte, error) { return nil, fmt.Errorf("missing") }})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range 100 {
				p.Submit(JobKey{CleanPath: fmt.Sprint(i, n)}, PriorityPrefetch, uint64(n), nil)
			}
		}()
	}
	wg.Add(1)
	go func() { defer wg.Done(); p.Close() }()
	wg.Wait()
	p.Close()
	if !p.WaitIdle(time.Second) {
		t.Fatal("closed pool busy")
	}
}
