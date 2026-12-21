// Package docir defines MarkStack's shared typed rich-document intermediate
// representation used by the PDF, DOCX and PNG export pipelines.
package docir

import (
	htmlnode "golang.org/x/net/html"

	"markstack/internal/vectorrender"
)

// ImageAsset is an immutable image payload shared across export consumers.
// Data is read-only; downstream code must never mutate it in place.
type ImageAsset struct {
	ID     string
	Format string
	Width  int
	Height int
	Data   []byte
}

// VectorItem carries one vector (formula or diagram) scene.
type VectorItem struct {
	Label    string
	Body     string
	Scene    vectorrender.Scene
	Inline   bool
	Math     bool
	Deferred bool
}

// SourceBlock records the editable source anchor of one top-level block.
type SourceBlock struct {
	Tag   string
	Start int
}

// Document is the immutable export IR. DocRoot owns the sanitized DOM tree and
// Main points at the <main> element inside it.
type Document struct {
	DocRoot           *htmlnode.Node
	Main              *htmlnode.Node
	Images            map[string]ImageAsset
	Vectors           []VectorItem
	PDFBlocks         []SourceBlock
	ContainsPageAlias bool
	IsMarkdown        bool
}
