//go:build markstackintegration && vivahead

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestMarkStackInlinePicture(t *testing.T) {
	const initial = "**前** ![图](pic.png \"不可改\") 后\r\n\r\n下一段\r\n"
	const after = "**前** ![图](pic.png \"不可改\") 后新\r\n\r\n下一段\r\n"
	const want = "**前** ![照片](pic.png \"不可改\") 后新\r\n\r\n下一段\r\n"
	h, d, shot := launchMarkStack(t, initial, "light", "zh-Hans", true)
	h.app.settings.DisableAutoSave = true
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pic := image.NewRGBA(image.Rect(0, 0, 160, 80))
	for x := 0; x < 160; x++ {
		for y := 0; y < 80; y++ {
			pic.SetRGBA(x, y, color.RGBA{40, uint8(120 + y), uint8(80 + x), 255})
		}
	}
	file, err := os.Create(filepath.Join(filepath.Dir(d.path), "pic.png"))
	must(err)
	must(png.Encode(file, pic))
	must(file.Close())
	before := h.hitLabeled("编辑 1")
	// The project tree and editor both have a Refresh button.
	refreshed := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "刷新" && !hit.IsLabel && hit.Bounds.X >= before.X {
			h.click(center(hit.Bounds))
			refreshed = true
			break
		}
	}
	if !refreshed {
		t.Fatal("missing editor refresh")
	}
	h.await("picture shares the text row", func() bool {
		return h.controlNamed("编辑 1") && h.hitLabeled("编辑 1").Height >= 80
	})
	h.settle()
	a, b := h.hitLabeled("编辑 1"), h.hitLabeled("编辑 2")
	if math.Abs(float64(a.Y-before.Y)) > 4 || a.Height > 96 {
		t.Fatalf("picture displaced the editable row: before=%v after=%v", before, a)
	}
	shot("picture-inline")
	if dir := os.Getenv("MARKSTACK_LITHE_PICTURES"); dir != "" {
		checkInlinePixels(t, filepath.Join(dir, "markstack-picture-inline.png"), a)
	}
	must(h.driver.Click(a.X+310, a.Y+a.Height/2))
	h.await("first click in picture paragraph", func() bool { return h.controlNamed("编辑段落") })
	h.settle()
	must(h.driver.Type("新"))
	h.await("append at line end", func() bool { return d.view.TextSnapshot().String() == after })
	h.settle()
	// Drag over the visible caption, between the two spaces.
	a = h.hitLabeled("编辑段落")
	y := a.Y + a.Height/2
	must(h.driver.Press(a.X+26+168, y, gfx.PointerButtonPrimary))
	must(h.driver.Move(a.X+42+168, y))
	must(h.driver.Release(a.X+42+168, y, gfx.PointerButtonPrimary))
	h.settle()
	must(h.driver.Compose("zhao"))
	must(h.driver.Paint())
	shot("picture-preedit")
	if math.Abs(float64(h.hitLabeled("编辑 2").Y-b.Y)) > 4 {
		t.Fatal("IME moved the next paragraph")
	}
	must(h.driver.CancelComposition())
	if got := d.view.TextSnapshot().String(); got != after {
		t.Fatalf("IME leaked: %q", got)
	}
	must(h.driver.Type("照片"))
	h.clickLabeled("保存")
	h.await("caption saved", func() bool { return !d.dirty() && h.shows("已保存") })
	if got := readText(t, d.path); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if math.Abs(float64(h.hitLabeled("编辑 2").Y-b.Y)) > 4 {
		t.Fatal("picture moved or disappeared after caption edit")
	}
	shot("picture-caption")
	if dir := os.Getenv("MARKSTACK_LITHE_PICTURES"); dir != "" {
		checkInlinePixels(t, filepath.Join(dir, "markstack-picture-caption.png"), h.hitLabeled("编辑段落"))
	}
	if !d.view.Undo() || d.view.TextSnapshot().String() != after {
		t.Fatal("undo did not restore original caption")
	}
}

// Test the native canvas output, independent of the underlying text field.
func checkInlinePixels(t *testing.T, path string, row gfx.Rect) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	scale := float32(img.Bounds().Dx()) / 1360
	left, pixels := -1, 0
	y := int((row.Y + row.Height/2) * scale)
	for i := 0; i < 270; i++ {
		red, green, blue, _ := img.At(int((row.X+float32(i))*scale), y).RGBA()
		if red>>8 < 75 && green>>8 > 125 && green>>8 < 205 && blue>>8 > 65 {
			if left < 0 {
				left = i
			}
			pixels++
		}
	}
	if left < 20 || left > 42 || pixels < 145 || pixels > 165 {
		t.Fatalf("expected image between prefix and caption, x=%d width=%d", left, pixels)
	}
}
