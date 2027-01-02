//go:build litheplugin && cgo

package main

import (
	"strings"
	"testing"
)

func BenchmarkLongDocumentExtents(b *testing.B) {
	p := newPanel()
	p.doc.ID = "d"
	p.doc.Markdown = []byte(strings.Repeat("把每次出发的时间、地点和**补能选择**记在这里。\n\n", 1100))
	p.projectReply(&p.doc)
	p.selectBlock(0)
	b.ReportAllocs()
	for b.Loop() {
		var height float32
		for i := range p.doc.Blocks {
			height += p.extent(i)
		}
		if height < 40000 {
			b.Fatal(height)
		}
	}
}
