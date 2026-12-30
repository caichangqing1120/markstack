package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"github.com/vivaui/viva/gfx"
	"image"
	"image/color"
	"image/gif"
	"markstack/internal/markdownmedia"
	"markstack/internal/mediadecode"
	"testing"
	"time"
)

func nativeGIF(t *testing.T) []byte {
	pal := color.Palette{color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	sample := gif.GIF{Delay: []int{7, 11}, LoopCount: 0}
	for i := 0; i < 2; i++ {
		frame := image.NewPaletted(image.Rect(0, 0, 12, 10), pal)
		for j := range frame.Pix {
			frame.Pix[j] = uint8(i)
		}
		sample.Image = append(sample.Image, frame)
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &sample); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
func TestAnimatedImageAsyncAndReference(t *testing.T) {
	data := nativeGIF(t)
	src := "![示例](motion.gif)\n"
	s := newAsyncImageState(t, src, map[string][]byte{"motion.gif": data})
	layoutAsyncImages(s)
	awaitAsyncImages(t, s)
	item := s.media.decodedImages[sha256.Sum256(data)]
	if item.animation == nil || item.pixelBytes != 12*10*4*2 || item.bitmap.Pix[2] != 255 {
		t.Fatalf("missing or incorrectly accounted preview %d", item.pixelBytes)
	}
	doc := s.session.Current()
	a := markdownmedia.Access{Path: doc.Path, Saved: doc.SavedLocation()}
	for _, budget := range []int{480, 960} {
		pic := a.ReferenceImages(context.Background(), []string{"motion.gif"}, budget)["motion.gif"]
		if pic.ID != item.bitmap.ID || pic.PixelBytes() != budget || (pic.Animation != nil) != (budget == 960) {
			t.Errorf("reference image budget %d: %d", budget, pic.PixelBytes())
		}
	}
	if doc.Text() != src || doc.Dirty() {
		t.Fatal("animation changed source")
	}
}
func TestAnimatedImageSyncAndDeadline(t *testing.T) {
	data := nativeGIF(t)
	s := newAsyncImageState(t, "![示例](motion.gif)", map[string][]byte{"motion.gif": data})
	s.preview.asyncImage.force = false
	frame, ok := previewImageBitmap(s, s.session.Current(), "motion.gif")
	if !ok {
		t.Fatal("sync preview missing")
	}
	clip := s.media.decodedImages[sha256.Sum256(data)].animation
	var canvas gfx.Canvas
	p := &s.preview.asyncImage.player
	for i, ms := range []int64{0, 72, 182, 362, 505} {
		canvas.BeginFrame()
		canvas.SetReduceMotion(i == 4)
		p.Begin(time.UnixMilli(ms), canvas.ReduceMotion())
		p.Bind(frame.ID, clip)
		box := gfx.Rect{Width: 120, Height: 100}
		if i == 2 {
			box.Y = 200
		}
		got := s.preview.animationFrame(&canvas, frame, box, gfx.Rect{Width: 150, Height: 110})
		p.End()
		canvas.EndFrame()
		wait, wake := canvas.NextFrame()
		if wake != (i != 2 && i != 4) || wake && wait <= 0 || (got.ID != frame.ID) != (i == 1 || i == 3) || got.Pix[0] != []byte{0, 255, 0, 255, 0}[i] {
			t.Errorf("step %d next=%s wake=%v changed=%v B=%d", i, wait, wake, got.ID != frame.ID, got.Pix[0])
		}
	}
}
func TestAnimatedImagePoolFallsBackWithinBudget(t *testing.T) {
	data := nativeGIF(t)
	for _, budget := range []int64{4096, 1 << 20} {
		pool := mediadecode.New(mediadecode.Options{Workers: 1, MaxInFlightBytes: budget, ReadFile: func(mediadecode.JobKey) ([]byte, error) { return data, nil }})
		got := make(chan mediadecode.Result, 1)
		if !pool.Submit(mediadecode.JobKey{CleanPath: "motion.gif", Size: int64(len(data))}, mediadecode.PriorityViewport, 0, func(r mediadecode.Result) { got <- r }) {
			t.Fatal("enqueue")
		}
		if !pool.WaitIdle(time.Second) {
			t.Fatal("decode time")
		}
		pool.Close()
		select {
		case r := <-got:
			if r.Err != nil || (r.Animation != nil) != (budget > 4096) || pool.Stats().PeakBytes > budget {
				t.Errorf("budget %d err %v static %v peak %d", budget, r.Err, r.Animation == nil, pool.Stats().PeakBytes)
			}
		default:
			t.Fatal("no result")
		}
	}
}
