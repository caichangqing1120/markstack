//go:build markstackintegration && vivahead

package workbench

import (
	"strings"
	"testing"
)

func TestMarkStackChunkedSnapshot(t *testing.T) {
	// The live buffer excludes the UTF-8 BOM. Put an emoji across the
	// host's first 128 KiB boundary and edit only the final paragraph.
	prefix := strings.Repeat(strings.Repeat("中文", 65)+"\r\n\r\n", 330)
	prefix += strings.Repeat("x", (128<<10)-1-len(prefix)) + "😀\r\n\r\n"
	const bom = "\ufeff"
	src := bom + prefix + "尾部 target\r\n"
	h, d, capture := openMarkStack(t, src, "light", "en")
	h.app.settings.DisableAutoSave = true
	initial := d.view.TextSnapshot().String()
	if initial != strings.TrimPrefix(src, bom) {
		t.Fatal("unexpected initial source")
	}
	h.clickLabeled("Find")
	h.await("find", func() bool { return h.controlNamed("Find in document") })
	h.clickLabeled("Find in document")
	h.typeText("target")
	h.clickLabeled("Find next")
	h.await("last result", func() bool { return h.controlNamed("Edit paragraph") && h.shows("尾部") })
	h.typeText("更新")
	want := strings.Replace(initial, "target", "更新", 1)
	h.await("chunked replacement", func() bool { return d.view.TextSnapshot().String() == want && h.shows("Modified") })
	capture("longdoc-edited")
	h.clickLabeled("Save")
	h.await("chunked save", func() bool { return !d.dirty() && h.shows("Saved") })
	if readText(t, d.path) != bom+want {
		t.Fatal("saved text differs from expected document")
	}
	if !d.view.Undo() || d.view.TextSnapshot().String() != initial {
		t.Fatal("chunked edit was not a single undo step")
	}
}
