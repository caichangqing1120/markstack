//go:build markstackintegration && vivahead

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"strings"
	"testing"
)

func TestMarkStackContinueAfterFormat(t *testing.T) {
	const src = "中文正文\n\n下一段"
	h, d, shot := launchMarkStack(t, src, "light", "zh-Hans", true)
	a := h.hitLabeled("编辑 1")
	y := a.Y + a.Height/2
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(h.driver.Press(a.X+16, y, gfx.PointerButtonPrimary))
	must(h.driver.Move(a.X+48, y))
	must(h.driver.Release(a.X+48, y, gfx.PointerButtonPrimary))
	h.settle()
	h.clickLabeled("格式")
	h.await("select", func() bool { return h.controlNamed("粗体") })
	h.clickLabeled("粗体")
	const bold = "中**文正**文\n\n下一段"
	h.await("format", func() bool { return d.view.TextSnapshot().String() == bold && h.shows("已修改") })
	h.settle()
	shot("continue-format")
	h.await("keep keyboard and selection", func() bool {
		return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
	})
	must(h.driver.Type("新"))
	const want = "中**新**文\n\n下一段"
	h.await("replace formatted selection", func() bool { return d.view.TextSnapshot().String() == want })
	markStackUndo(t, h, 0)
	h.await("undo while preserving format", func() bool { return d.view.TextSnapshot().String() == bold })
	h.clickLabeled("保存")
	h.await("persist after undo", func() bool { return !d.dirty() && readText(t, d.path) == bold })
}

func TestMarkStackWrappedWriting(t *testing.T) {
	src := strings.Repeat("中文", 63) + "尾部"
	h, d, shot := launchMarkStack(t, src+"\n\n下一段", "light", "zh-Hans", true)
	h.settle()
	a := h.hitLabeled("编辑 1")
	// The host also records the input underneath the painted runs. Locate the
	// visible lines by their writing font, then click the measured second line.
	var lines []string
	var target gfx.Rect
	for _, label := range h.driver.Snapshot().Texts {
		if label.Bounds.Y < a.Y || label.Bounds.Y >= a.Y+a.Height || label.Style.Size != 16 || !strings.Contains(label.Value, "中文") {
			continue
		}
		lines = append(lines, label.Value)
		if len(lines) == 2 {
			target = label.Bounds
		}
	}
	if len(lines) < 2 || strings.Join(lines, "") != src {
		t.Fatalf("incomplete visible lines %q", lines)
	}
	line := lines[0]
	shot("wrap-before")
	if err := h.driver.Click(target.X+1, target.Y+target.Height/2); err != nil {
		t.Fatal(err)
	}
	h.await("focus second line", func() bool {
		return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
	})
	h.typeText("新")
	h.clickLabeled("保存")
	h.await("saved after wrap", func() bool { return !d.dirty() && h.shows("已保存") })
	shot("wrap-saved")
	if got := readText(t, d.path); got != line+"新"+src[len(line):]+"\n\n下一段" {
		t.Fatalf("first line %q, saved %q", line, got)
	}
}

func TestMarkStackWrappedBold(t *testing.T) {
	// The same visible text fits at the native input font but wraps at the writing font.
	const tail = "\n\n下一段"
	body := strings.Repeat("中文", 34) + "尾部"
	h, d, shot := launchMarkStack(t, "**"+body+"**"+tail, "light", "zh-Hans", true)
	h.settle()
	a := h.hitLabeled("编辑 1")
	var first, second string
	var target gfx.Rect
	for _, label := range h.driver.Snapshot().Texts {
		if label.Bounds.Y < a.Y || label.Bounds.Y >= a.Y+a.Height || label.Style.Weight < .3 || !strings.HasPrefix(label.Value, "中") && !strings.HasPrefix(label.Value, "文") {
			continue
		}
		if first == "" {
			first = label.Value
			continue
		}
		second = label.Value
		target = label.Bounds
		break
	}
	shot("wrapped-bold")
	if first == "" || second == "" || first+second != body {
		t.Fatalf("expected two visible bold lines, got %q and %q", first, second)
	}
	if err := h.driver.Click(target.X+1, target.Y+target.Height/2); err != nil {
		t.Fatal(err)
	}
	h.await("second bold line", func() bool {
		return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
	})
	h.typeText("新")
	h.clickLabeled("保存")
	h.await("saved bold wrap", func() bool { return !d.dirty() && h.shows("已保存") })
	shot("wrapped-bold-saved")
	if got := readText(t, d.path); got != "**"+first+"新"+second+"**"+tail {
		t.Fatalf("wrong wrapped insertion %q", got)
	}
}

// A very long styled paragraph must remain editable, even when it exceeds
// the paint callback budget. The native input owns scrolling in that case.
func TestMarkStackNarrowWriting(t *testing.T) {
	for _, n := range []int{45, 650} {
		body := strings.Repeat("中文", n) + "尾部"
		const tail = "\n\n下一段"
		h, d, shot := launchMarkStack(t, "**"+body+"**"+tail, "light", "zh-Hans", true)
		if err := h.driver.Resize(900, 780); err != nil {
			t.Fatal(err)
		}
		h.settle()
		a := h.hitLabeled("编辑 1")
		if n == 45 {
			var rows int
			for _, l := range h.driver.Snapshot().Texts {
				if l.Bounds.Y >= a.Y && l.Bounds.Y < a.Y+a.Height && l.Style.Weight >= .3 && strings.Contains(l.Value, "中文") {
					rows++
				}
			}
			if rows < 3 || a.Height < float32(rows)*21 {
				t.Fatalf("narrow bold layout has %d lines within %.1f", rows, a.Height)
			}
		}
		if err := h.driver.Click(a.X+20, a.Y+15); err != nil {
			t.Fatal(err)
		}
		h.await("narrow paragraph accepts clicks", func() bool {
			return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
		})
		h.typeText("新")
		h.clickLabeled("保存")
		h.await("persist narrow paragraph", func() bool { return !d.dirty() && h.shows("已保存") })
		if got := readText(t, d.path); got != "**中新"+body[len("中"):]+"**"+tail {
			t.Fatalf("narrow paragraph insertion %.50q", got)
		}
		if n == 45 {
			shot("narrow-styled")
		} else {
			shot("narrow-native")
		}
	}
}
