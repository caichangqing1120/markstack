package session

import (
	"errors"
	"testing"

	"markstack/internal/workspace"
)

func TestImageCommandRefusesBadRuneBoundariesAndKeepsHistory(t *testing.T) {
	d := New().Current()
	const src = "甲\r\n尾"
	d.ResetCleanContent("图片.md", src)
	const link = "![图](assets/a.png)"
	for _, at := range []int{-1, 1, len(src) + 1} {
		r := d.ImageCommand(at, at, link, false)
		if r.Err == nil || d.Text() != src {
			t.Fatalf("bad offset %d accepted", at)
		}
	}
	pos := len("甲")
	r := d.ImageCommand(pos, pos, link, false)
	if err := d.ApplyImageCommand(r); err != nil || d.Text() != "甲"+link+"\r\n尾" {
		t.Fatal(d.Text(), err)
	}
	if !d.Editor.Undo() || d.Text() != src {
		t.Fatalf("undo: %q", d.Text())
	}
}

func TestImageInsertionDoesNotApplyAfterReplacement(t *testing.T) {
	d := New().Current()
	d.ResetCleanContent("a.md", "ABC")
	p := d.ImageCommand(0, 1, "![image](pic.png)", false)
	if p.Err != nil {
		t.Fatal(p.Err)
	}
	if err := d.EditRange(0, 1, "X"); err != nil {
		t.Fatal(err)
	}
	if err := d.ApplyImageCommand(p); !errors.Is(err, workspace.ErrConflict) || d.Text() != "XBC" {
		t.Fatal(d.Text(), err)
	}
	other := New().Current()
	other.ResetCleanContent("b.md", "ABC")
	if err := other.ApplyImageCommand(p); !errors.Is(err, workspace.ErrConflict) || other.Text() != "ABC" {
		t.Fatal("cross-tab command", err)
	}
}
