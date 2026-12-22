package main

import (
	"testing"

	"github.com/vivaui/viva/markdown"
)

func TestFormulaLookupUsesBlockIndexInSparseDisplayMap(t *testing.T) {
	var doc markdown.Document
	doc.Parse("a\n\nb\n\nc\n\nd\n\nformula")
	code := codeBlockEditor{active: true, renderedIndex: 4}
	display := map[int]bool{4: true}
	if !code.isTechnical(&doc, display) {
		t.Fatal("formula at index 4 lost in single-entry map")
	}
	code.renderedIndex = 0
	if code.isTechnical(&doc, display) {
		t.Fatal("non-formula block classified as formula")
	}
	code.renderedIndex = len(doc.Blocks)
	if code.isTechnical(&doc, display) {
		t.Fatal("stale index accepted")
	}
}
