//go:build litheplugin && cgo

package main

import (
	"strings"
	"testing"
)

func TestTableRevealScrollsToTheMatchingCell(t *testing.T) {
	p := canvasPanel(t, "|A|B|\n|---|---|\n"+strings.Repeat("|a|b|\n", 45)+"|other|target|\n")
	p.find("target")
	if p.selected != 0 || p.cell != 93 {
		t.Fatal(p.selected, p.cell)
	}
	top, height := p.focusRect(0, 10)
	if top != 10+46*34 || height != 34 {
		t.Fatalf("scroll target %v+%v", top, height)
	}
	if p.extent(0) != 47*34+rowGap {
		t.Fatal(p.extent(0))
	}
}
