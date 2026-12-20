package main

import (
	"fmt"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"image"
	"image/color"
	"markstack/internal/imagecodec"
	"markstack/internal/mediadecode"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestH82MarkdownImageSyncSecurityProbeAndCompat(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	if e := os.WriteFile(path, []byte("images"), 0600); e != nil {
		t.Fatal(e)
	}
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.png"), imagePNG(t, 2, 1), 0600)
	if e := os.Symlink(outside, filepath.Join(root, "escape")); e != nil {
		t.Fatal(e)
	}
	state := newModel()
	defer state.shutdownBackground()
	state.openFile(path)
	state.preview.asyncImage.force = true
	for _, dest := range []string{"../../secret.png", "escape/secret.png", "missing.png"} {
		if _, ok := previewImageBitmap(state, state.session.Current(), dest); ok {
			t.Fatalf("accepted %s", dest)
		}
	}
	if state.preview.asyncImage.pool != nil && state.preview.asyncImage.pool.Stats().Submitted != 0 {
		t.Fatal("unsafe asset queued")
	}
}

func newAsyncImageState(t *testing.T, source string, assets map[string][]byte) *model {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for name, data := range assets {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	state := newModel()
	state.openFile(path)
	state.preview.asyncImage.force = true
	state.previewRect = ui.Rect{Width: 420, Height: 588}
	state.parseEditableMarkdown(source)
	t.Cleanup(func() { state.shutdownBackground(); clearPreviewImageTargetCache(&state.media) })
	return state
}
func layoutAsyncImages(state *model) {
	current := state.session.Current()
	state.preview.documentID = current.ID
	state.preview.source = current.Text()
	images := state.markdownPreviewImages(current)
	var canvas gfx.Canvas
	canvas.SetTextEngine(app.PlatformTextEngine())
	state.preview.Layout(&canvas, components.MarkdownStyle{Size: 16, LineHeight: 26}, &state.parsed, 420, images, state.media.markdownInlineBlocks, nil)
}
func awaitAsyncImages(t *testing.T, state *model) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state.drainUIQueue()
		if state.preview.asyncImage.pool.WaitIdle(time.Millisecond) {
			state.drainUIQueue()
			return
		}
	}
	t.Fatalf("decode timeout %+v", state.preview.asyncImage.pool.Stats())
}
func TestH80MarkdownImageViewportPriorityAndBoundedPool(t *testing.T) {
	assets := make(map[string][]byte)
	var source strings.Builder
	for i := 1; i <= 40; i++ {
		name := fmt.Sprintf("%02d.png", i)
		data := imagePNG(t, i, 1)
		if i%2 == 0 {
			name = fmt.Sprintf("%02d.svg", i)
			data = []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="1"><rect width="%d" height="1" fill="red"/></svg>`, i, i))
		}
		assets[name] = data
		fmt.Fprintf(&source, "![%d](%s)\n\n", i, name)
	}
	state := newAsyncImageState(t, source.String(), assets)
	release := make(chan struct{})
	started := make(chan int, 40)
	var active, peak atomic.Int32
	state.preview.initImagePool(state, mediadecode.Options{Workers: 2, MaxQueue: 40, Decode: func(data []byte) (imagecodec.Pixels, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		pixels, _, err := imagecodec.DecodePixels(data)
		started <- pixels.Width
		<-release
		return pixels, err
	}})
	layoutAsyncImages(state)
	<-started
	<-started
	if s := state.preview.asyncImage.pool.Stats(); s.Running != 2 || s.Queued > 40 {
		t.Fatalf("stats %+v", s)
	}
	state.previewScroll = state.preview.blocks[29].top
	state.preview.Height() // Exercise the same cached-frame hook as scrolling.
	stats := state.preview.asyncImage.pool.Stats()
	if stats.Promoted < 6 {
		t.Fatalf("viewport did not promote queued jobs %+v", stats)
	}
	close(release)
	awaitAsyncImages(t, state)
	var order []int
	for len(started) > 0 {
		order = append(order, <-started)
	}
	positions := make(map[int]int)
	for i, n := range order {
		positions[n] = i
	}
	for n := 30; n <= 35; n++ {
		if positions[n] >= positions[15] {
			t.Fatalf("viewport %d decoded after offscreen 15: %v", n, order)
		}
	}
	if peak.Load() != 2 {
		t.Fatalf("concurrency peak=%d", peak.Load())
	}
	t.Logf("promoted=%d peak=%d queue=%d decode order=%v", stats.Promoted, peak.Load(), stats.Queued, order)
}
func TestH81MarkdownImageAntiFlickerScrollAnchorAndShutdown(t *testing.T) {
	state := newAsyncImageState(t, "![A](a.png)\n\nReading line\n", map[string][]byte{"a.png": imagePNG(t, 420, 420)})
	permits := make(chan struct{}, 4)
	started := make(chan struct{}, 4)
	state.preview.initImagePool(state, mediadecode.Options{Workers: 2, Decode: func(data []byte) (imagecodec.Pixels, error) {
		started <- struct{}{}
		<-permits
		p, _, err := imagecodec.DecodePixels(data)
		return p, err
	}})
	layoutAsyncImages(state)
	<-started
	before := state.preview.blocks[0]
	if before.imageHeight != 180 {
		t.Fatalf("unknown height=%v", before.imageHeight)
	}
	state.previewScroll = before.top + before.height + 40
	oldScroll := state.previewScroll
	lineY := state.preview.blocks[1].top - oldScroll
	permits <- struct{}{}
	awaitAsyncImages(t, state)
	if state.previewScroll != oldScroll+240 || state.preview.blocks[1].top-state.previewScroll != lineY || state.preview.blocks[0].top != before.top {
		t.Fatalf("scroll=%v want=%v readingY=%v want=%v", state.previewScroll, oldScroll+240, state.preview.blocks[1].top-state.previewScroll, lineY)
	}
	layoutAsyncImages(state)
	original := state.preview.blocks[0].image
	if original.Width != 420 {
		t.Fatal("decoded image missing")
	}
	asset := filepath.Join(filepath.Dir(state.session.Current().Path), "a.png")
	os.WriteFile(asset, imagePNGColor(t, 420, 420, color.NRGBA{B: 255, A: 255}), 0600)
	now := time.Now().Add(time.Second)
	os.Chtimes(asset, now, now)
	// Cached-frame refresh alone detects a changed revision.
	state.preview.Height()
	<-started
	old, ok := previewImageBitmap(state, state.session.Current(), "a.png")
	if !ok || old.ID != original.ID || len(old.Pix) == 0 {
		t.Fatal("hot update discarded old bitmap")
	}
	state.media.markdownBlocks = nil
	layoutAsyncImages(state)
	if state.preview.blocks[0].image.ID != original.ID || state.preview.blocks[0].imageHeight != 420 {
		t.Fatal("hot update flashed or changed height")
	}
	permits <- struct{}{}
	awaitAsyncImages(t, state)
	layoutAsyncImages(state)
	if state.preview.blocks[0].image.ID == original.ID {
		t.Fatal("hot update did not replace bitmap")
	}
	// A completion from an older window generation never mutates UI caches.
	os.Chtimes(asset, now.Add(time.Second), now.Add(time.Second))
	state.preview.Height()
	<-started
	state.runtime.windowGen.Add(1)
	permits <- struct{}{}
	awaitAsyncImages(t, state)
	if state.media.markdownBlocks == nil {
		t.Fatal("old generation callback reached UI")
	}
	// Shutdown must join a running decoder and discard its late completion.
	state.preview.Height()
	<-started
	go func() { permits <- struct{}{} }()
	state.shutdownBackground()
	if !state.preview.asyncImage.pool.WaitIdle(time.Second) || state.preview.asyncImage.pool.Submit(mediadecode.JobKey{}, mediadecode.PriorityViewport, 0, nil) {
		t.Fatal("shutdown did not close pool")
	}
}
func TestH81MarkdownImageKnownDimensionsAndHTMLRatio(t *testing.T) {
	for _, source := range []string{"![A](a.png)\n", `<img src="a.png" width="420" height="210">`} {
		t.Run(source, func(t *testing.T) {
			state := newAsyncImageState(t, source, map[string][]byte{"a.png": imagePNG(t, 420, 210)})
			if strings.HasPrefix(source, "!") {
				state.preview.rememberImageDimensions(imageDimensionKey(state.session.Current().Path, "a.png"), image.Pt(420, 210))
			}
			layoutAsyncImages(state)
			if state.preview.blocks[0].imageHeight != 210 {
				t.Fatalf("known placeholder height=%v", state.preview.blocks[0].imageHeight)
			}
			state.previewScroll = 300
			awaitAsyncImages(t, state)
			if state.previewScroll != 300 {
				t.Fatal("known dimensions changed scroll")
			}
			for n := range 600 {
				state.preview.rememberImageDimensions(fmt.Sprint(n), image.Pt(1, 1))
			}
			if len(state.preview.asyncImage.dims) > 512 {
				t.Fatal("unbounded dimension cache")
			}
		})
	}
}
