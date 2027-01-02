package main

import "testing"

func TestDeferPartialListMarkerOnNewLine(t *testing.T) {
	for _, marker := range []string{"-", "- ", "+ ", "* ", "1. ", "1) "} {
		p := canvasPanel(t, "服务\n")
		p.selectBlock(0)
		text := "服务\n" + marker
		p.input(text, false, len(text), len(text))
		if q, ok := p.next(); ok {
			t.Errorf("sent incomplete marker %q: %+v", marker, q)
		}
		p.input(text+"1", false, len(text)+1, len(text)+1)
		if q, ok := p.next(); !ok || q.Change == nil || q.Change.Text != text+"1" {
			t.Errorf("lost completed marker %q", marker)
		}
	}
}
