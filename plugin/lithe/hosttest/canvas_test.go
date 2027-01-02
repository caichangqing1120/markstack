//go:build markstackintegration && vivahead

package workbench

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarkStackLongDocumentSearch(t *testing.T) {
	src := "# 题目\n\n- 中文\n  - nested\n\n[文档](https://example.org)\n\n![图](pic.png)\n\n| A | B |\n|---|---|\n| a | b |\n\n```go\nprintln(1)\n```\n\n" + strings.Repeat("middle\n\n", 300) + "尾部 target\n"
	h, d, capture := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	h.clickLabeled("Read")
	h.await("read", func() bool { return h.controlNamed("Edit") })
	h.clickLabeled("Edit")
	h.await("canvas", func() bool { return h.controlNamed("Edit 1") })
	if readText(t, d.path) != src || d.dirty() || d.view.TextSnapshot().String() != src {
		t.Fatal("roundtrip modified source")
	}
	h.clickLabeled("Find")
	h.await("find", func() bool { return h.controlNamed("Find in document") })
	h.clickLabeled("Find in document")
	h.typeText("target")
	h.clickLabeled("Find next")
	h.await("focused last result", func() bool { return h.controlNamed("Edit paragraph") && h.shows("尾部") })
	capture("long-find")
	h.typeText("更新")
	h.await("replace", func() bool { return d.view.TextSnapshot().String() == strings.Replace(src, "target", "更新", 1) })
}
func TestMarkStackCellsAndRange(t *testing.T) {
	src := "one\n\ntwo\n\n| A | B |\n|---|---|\n| a | b |\n"
	h, d, capture := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	markStackEditField(t, h, "Edit 1")
	h.clickLabeled("Format")
	h.clickLabeled("Multi-block")
	h.await("joined field", func() bool { return h.controlNamed("Apply") })
	h.settle()
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(1, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := h.driver.Clipboard(); got != "ne\n\ntw" {
		t.Fatalf("cross-block copy %q", got)
	}
	h.driver.SetClipboard("k\n\nhell")
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickLabeled("Apply")
	want := strings.Replace(src, "one\n\ntwo", "ok\n\nhello", 1)
	h.await("range committed", func() bool { return d.view.TextSnapshot().String() == want && h.controlNamed("Edit 3") })
	markStackEditField(t, h, "Edit 3")
	h.clickLabeled("Format")
	h.clickLabeled("Next cell")
	h.await("second header", func() bool { return h.shows("Column 2") && h.controlNamed("Edit paragraph") })
	capture("table")
	h.clickLabeled("Edit paragraph")
	if err := h.driver.SelectText(0, 1); err != nil {
		t.Fatal(err)
	}
	h.typeText("名称")
	h.await("cell committed", func() bool { return d.view.TextSnapshot().String() == strings.Replace(want, " B ", " 名称 ", 1) })
}

func TestMarkStackLocalImage(t *testing.T) {
	const src = "前 ![图](pic.png) 后\n"
	h, d, capture := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	img := image.NewRGBA(image.Rect(0, 0, 128, 64))
	for i := 0; i < 128; i++ {
		for j := 0; j < 64; j++ {
			img.SetRGBA(i, j, color.RGBA{40, 160, uint8(100 + i), 255})
		}
	}
	f, err := os.Create(filepath.Join(filepath.Dir(d.path), "pic.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	h.clickLabeled("Read")
	h.await("reading", func() bool { return h.controlNamed("Edit") })
	capture("image-reading")
	h.clickLabeled("Edit")
	h.await("image paragraph", func() bool { return h.controlNamed("Edit 1") })
	capture("image-edit")
	markStackEditField(t, h, "Edit 1")
	if err := h.driver.SelectText(0, 1); err != nil {
		t.Fatal(err)
	}
	h.typeText("新")
	h.await("preserved image", func() bool { return d.view.TextSnapshot().String() == "新 ![图](pic.png) 后\n" })
}
