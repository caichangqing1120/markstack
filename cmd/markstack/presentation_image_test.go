package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownview"
)

func TestPresentationImageFormatsAndAttributesUseSharedPreview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "deck.md")
	const source = "![legacy](p.png \"markstack-width=50%\")\n\n<img src=\"p.png\" alt=\"HTML\" title=\"kept\" width=\"280\" align=\"right\" />\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "p.png"), imagePNG(t, 600, 300), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	defer state.shutdownBackground()
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	var doc markdown.Document
	markdownview.Parse(&doc, source, true)
	images := loadSlidePreviewImages(state, state.session.Current(), &doc, source)
	if len(images) != 2 {
		t.Fatalf("presentation lost Markdown/HTML image: images=%+v blocks=%+v", images, doc.Blocks)
	}
	var legacy, html bool
	for _, picture := range images {
		if picture.alt == "legacy" {
			legacy = picture.ref.Title == "markstack-width=50%" && picture.widthPct == 0
		}
		if picture.alt == "HTML" {
			html = picture.widthPx == 280 && picture.align == "right" && picture.ref.HTML && picture.ref.Title == "kept"
		}
	}
	if !legacy || !html {
		t.Fatalf("presentation lost attributes or changed legacy dimensions: %+v", images)
	}
}
