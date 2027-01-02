//go:build markstackintegration && vivahead

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"testing"
)

// Use the real shortcut path without a paint, a sleep, or an explicit
// document sync between typing the last character and pressing Save.
func TestMarkStackSavePendingInput(t *testing.T) {
	checkMarkStackSave(t, gfx.ModifierAlt)
}

func checkMarkStackSave(t *testing.T, extra gfx.Modifiers) {
	for _, tc := range []struct {
		name, source, input, want string
		enter                     bool
	}{
		{"plain", "中文正文", "新", "中文正文新", false},
		{"list", "- 1123", "esa", "- 1123\n- esa", true},
		{"rapid", "最后一段", "连续输入", "最后一段连续输入", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d, _ := launchMarkStack(t, tc.source, "light", "zh-Hans", true)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			a := h.hitLabeled("编辑 1")
			must(h.driver.Click(a.X+200, a.Y+a.Height/2))
			h.await("writing in current tab", func() bool {
				return h.controlNamed("编辑段落") && h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d
			})
			if tc.enter {
				must(h.driver.Key(gfx.KeyEnter, 0))
			}
			if tc.name == "rapid" {
				for _, c := range tc.input {
					must(h.driver.Type(string(c)))
					must(h.driver.Paint())
				}
			} else {
				must(h.driver.Type(tc.input))
			}
			_, err := h.driver.ShortcutChord(primaryModifier()|extra, 's')
			must(err)
			h.await("last input reached host", func() bool { return d.view.TextSnapshot().String() == tc.want })
			h.await("disk includes the last input", func() bool { return !d.dirty() && readText(t, d.path) == tc.want })
			h.settle()
			if got := readText(t, d.path); got != tc.want || d.dirty() {
				t.Fatalf("saved %q, expected %q", got, tc.want)
			}
			t.Logf("saved %q", tc.want)
			must(h.driver.Type("改"))
			h.await("subsequent edit stays dirty", func() bool { return d.dirty() && d.view.TextSnapshot().String() == tc.want+"改" })
			h.settle()
			if got := readText(t, d.path); got != tc.want {
				t.Fatalf("unsolicited save %q", got)
			}
		})
	}
}

func TestMarkStackSaveDoesNotCommitPreedit(t *testing.T) {
	const src = "中文正文"
	h, d, _ := launchMarkStack(t, src, "light", "zh-Hans", true)
	h.clickLabeled("编辑 1")
	h.await("focused", func() bool { return h.controlNamed("编辑段落") })
	if err := h.driver.Compose("hou"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if _, err := h.driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, 's'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if err := h.driver.CancelComposition(); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if d.dirty() || readText(t, d.path) != src || d.view.TextSnapshot().String() != src {
		t.Fatal("save committed preedit")
	}
}
