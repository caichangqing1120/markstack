package imagecodec

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"
)

func motionSample(t *testing.T, loops int, disposal byte) []byte {
	t.Helper()
	palette := color.Palette{color.Transparent, color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	g := gif.GIF{LoopCount: loops, Config: image.Config{ColorModel: palette, Width: 3, Height: 1}, Delay: []int{5, 9, 12}, Disposal: []byte{gif.DisposalNone, disposal, gif.DisposalNone}}
	for i, r := range []image.Rectangle{image.Rect(0, 0, 3, 1), image.Rect(1, 0, 3, 1), image.Rect(2, 0, 3, 1)} {
		p := image.NewPaletted(r, palette)
		p.Pix[0] = uint8(i + 1)
		if i == 0 {
			p.Pix[1], p.Pix[2] = 1, 1
		}
		g.Image = append(g.Image, p)
	}
	var dst bytes.Buffer
	if err := gif.EncodeAll(&dst, &g); err != nil {
		t.Fatal(err)
	}
	return dst.Bytes()
}
func TestGIFFrames(t *testing.T) {
	for _, dispose := range []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground} {
		data := motionSample(t, -1, dispose)
		p, err := DecodeAnimatedPreview(data, 64<<20)
		if err != nil || p.Animation == nil || p.Width != 3 || p.PixelBytes() != 36 {
			t.Fatalf("animation %v, err %v", p, err)
		}
		a := p.Animation
		frame, index, wait := a.At(52 * time.Millisecond)
		if !bytes.Equal(frame.Pix, []byte{0, 0, 255, 255, 0, 255, 0, 255, 0, 0, 255, 255}) || index != 1 || wait != 88*time.Millisecond {
			t.Fatalf("overlay %v %d %s", frame.Pix, index, wait)
		}
		frame, index, wait = a.At(500 * time.Millisecond)
		middle := map[byte][]byte{gif.DisposalNone: {0, 255, 0, 255}, gif.DisposalPrevious: {0, 0, 255, 255}, gif.DisposalBackground: {0, 0, 0, 0}}[dispose]
		if !bytes.Equal(frame.Pix[4:8], middle) || !bytes.Equal(frame.Pix[8:], []byte{255, 0, 0, 255}) || index != 2 || wait != 0 {
			t.Fatalf("dispose %d: %v %d %s", dispose, frame.Pix, index, wait)
		}
		if !bytes.Equal(p.Pix, bytes.Repeat([]byte{0, 0, 255, 255}, 3)) {
			t.Fatal("frame 0 was mutated")
		}
	}
}
func TestGIFClock(t *testing.T) {
	const ms = time.Millisecond
	for _, tc := range []struct {
		loops   int
		elapsed time.Duration
		index   int
		wait    time.Duration
	}{
		{-1, 0, 0, 50 * ms}, {-1, 50 * ms, 1, 90 * ms}, {-1, 140 * ms, 2, 0}, {-1, 260 * ms, 2, 0}, {0, 260 * ms, 0, 50 * ms}, {1, 260 * ms, 0, 50 * ms}, {1, 520 * ms, 2, 0}, {0, 600 * ms, 1, 60 * ms},
	} {
		p, err := DecodeAnimatedPreview(motionSample(t, tc.loops, 0), 128)
		if err != nil {
			t.Fatal(err)
		}
		_, i, wait := p.Animation.At(tc.elapsed)
		if i != tc.index || wait != tc.wait {
			t.Errorf("loops %d time %s got %d/%s want %d/%s", tc.loops, tc.elapsed, i, wait, tc.index, tc.wait)
		}
	}
}
func TestGIFLimitsAndFallback(t *testing.T) {
	sample := motionSample(t, 0, 0)
	p, err := DecodeAnimatedPreview(sample, 35)
	if err != nil || p.Animation != nil || len(p.Pix) != 12 {
		t.Fatalf("expected bounded first frame %v %v", p, err)
	}
	if _, err := DecodeAnimatedPreview(sample, 11); err == nil {
		t.Fatal("static budget exceeded")
	}
	for i := 0; i < len(sample); i++ {
		if AnimationReservation(sample[:i]) != 0 {
			t.Fatalf("incomplete input allocated animation at %d", i)
		}
	}
	tooWide := bytes.Clone(sample)
	tooWide[6], tooWide[7] = 255, 255
	if AnimationReservation(tooWide) > 0 {
		t.Fatal("accepted an oversized canvas")
	}
	if _, err := DecodeAnimatedPreview(tooWide, 1<<26); err == nil {
		t.Fatal("oversized static accepted")
	}
	g, err := gif.DecodeAll(bytes.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	for len(g.Image) <= maxGIFFrames {
		g.Image = append(g.Image, g.Image[0])
		g.Delay = append(g.Delay, 1)
		g.Disposal = append(g.Disposal, 0)
	}
	var dst bytes.Buffer
	if err := gif.EncodeAll(&dst, g); err != nil {
		t.Fatal(err)
	}
	if AnimationReservation(dst.Bytes()) != 0 {
		t.Fatal("too many frames")
	}
	p, err = DecodeAnimatedPreview(dst.Bytes(), 64<<20)
	if err != nil || p.Animation != nil || p.PixelBytes() != 12 {
		t.Fatalf("static fallback %v %v", p, err)
	}
}
func TestGIFPlayerViewportClock(t *testing.T) {
	p, _ := DecodeAnimatedPreview(motionSample(t, 0, 0), 64<<20)
	var player Player
	draw := func(ms int, visible, reduced bool) (int, time.Duration) {
		t.Helper()
		player.Begin(time.UnixMilli(int64(ms)), reduced)
		player.Bind(p.ID, p.Animation)
		defer player.End()
		if !visible {
			return 0, 0
		}
		frame, wait, ok := player.Show(p.ID)
		if !ok {
			return 0, 0
		}
		repeat, next, _ := player.Show(p.ID)
		if repeat.ID != frame.ID || next != wait {
			t.Fatal("drawing twice advanced playback")
		}
		if frame.ID == p.ID {
			return 0, wait
		}
		if frame.Pix[8] == 255 {
			return 2, wait
		}
		return 1, wait
	}
	if i, w := draw(0, true, false); i != 0 || w != 50*time.Millisecond {
		t.Fatal(i, w)
	}
	if i, w := draw(60, true, false); i != 1 || w != 80*time.Millisecond {
		t.Fatal(i, w)
	}
	draw(61, false, false)
	if i, w := draw(800, true, false); i != 1 || w != 80*time.Millisecond {
		t.Fatal("hidden playback advanced", i, w)
	}
	if i, w := draw(820, true, true); i != 0 || w != 0 {
		t.Fatal("reduced motion", i, w)
	}
	if i, w := draw(2000, true, false); i != 1 || w != 80*time.Millisecond {
		t.Fatal("resumed", i, w)
	}
	player.Begin(time.Now(), false)
	player.End()
	if len(player.items) != 0 {
		t.Fatal("evicted animation was retained")
	}
}
