package docir

import (
	"crypto/sha256"
	"reflect"
	"testing"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestH99CloneDOMIsolation(t *testing.T) {
	root := &htmlnode.Node{Type: htmlnode.DocumentNode}
	main := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Main, Data: "main"}
	heading := &htmlnode.Node{
		Type: htmlnode.ElementNode, DataAtom: atom.H2, Data: "h2",
		Attr: []htmlnode.Attribute{{Key: "class", Val: "title"}},
	}
	heading.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "hello 😀"})
	main.AppendChild(heading)
	main.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "tail"})
	root.AppendChild(main)
	data := []byte{1, 2, 3, 4}
	doc := &Document{
		DocRoot: root,
		Main:    main,
		Images: map[string]ImageAsset{
			"ms-img-1": {ID: "ms-img-1", Format: "png", Width: 1, Height: 1, Data: data},
		},
		Vectors:           []VectorItem{{Label: "x"}},
		PDFBlocks:         []SourceBlock{{Tag: "p", Start: 0}},
		ContainsPageAlias: true,
		IsMarkdown:        true,
	}
	before := sha256.Sum256(doc.Images["ms-img-1"].Data)
	for i := 0; i < 3; i++ {
		clone := doc.CloneDOM()
		if clone == doc || clone.DocRoot == doc.DocRoot || clone.Main == doc.Main {
			t.Fatal("CloneDOM shared DOM nodes")
		}
		assertDeepClone(t, doc.DocRoot, clone.DocRoot)
		// Mutate the clone in place like export transformations do.
		clone.Main.FirstChild.FirstChild.Data = "changed"
		clone.Main.FirstChild.Attr = append(clone.Main.FirstChild.Attr, htmlnode.Attribute{Key: "data-x", Val: "1"})
		clone.Main.Attr = append(clone.Main.Attr, htmlnode.Attribute{Key: "data-y", Val: "2"})
		clone.Main.RemoveChild(clone.Main.FirstChild)
		clone.Main.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "extra"})
		if clone.Images["ms-img-1"].Data[0] != 1 || len(clone.Vectors) != 1 {
			t.Fatal("clone did not share read-only assets")
		}
	}
	if doc.Main.FirstChild.Data != "h2" || doc.Main.FirstChild.FirstChild.Data != "hello 😀" {
		t.Fatalf("master document mutated: %q %q", doc.Main.FirstChild.Data, doc.Main.FirstChild.FirstChild.Data)
	}
	if len(doc.Main.Attr) != 0 || len(doc.Main.FirstChild.Attr) != 1 || doc.Main.LastChild.Data != "tail" {
		t.Fatalf("master attributes/children mutated: main=%v heading=%v", doc.Main.Attr, doc.Main.FirstChild.Attr)
	}
	if after := sha256.Sum256(doc.Images["ms-img-1"].Data); after != before {
		t.Fatal("image asset mutated")
	}
	if doc.Main != root.FirstChild || CloneDOM(nil) != nil {
		t.Fatal("main pointer or nil clone mismatch")
	}
}

func assertDeepClone(t *testing.T, original, clone *htmlnode.Node) {
	t.Helper()
	if original == clone {
		t.Fatalf("clone reused node pointer for %q", original.Data)
	}
	if original.Type != clone.Type || original.DataAtom != clone.DataAtom || original.Data != clone.Data || original.Namespace != clone.Namespace {
		t.Fatalf("node mismatch: %+v != %+v", original, clone)
	}
	if len(original.Attr) != len(clone.Attr) || !reflect.DeepEqual(original.Attr, clone.Attr) {
		t.Fatalf("attribute mismatch on %q: %v != %v", original.Data, original.Attr, clone.Attr)
	}
	if len(original.Attr) > 0 && &original.Attr[0] == &clone.Attr[0] {
		t.Fatalf("clone shared attribute backing array on %q", original.Data)
	}
	a, b := original.FirstChild, clone.FirstChild
	for a != nil || b != nil {
		if a == nil || b == nil {
			t.Fatalf("child count mismatch on %q", original.Data)
		}
		assertDeepClone(t, a, b)
		a, b = a.NextSibling, b.NextSibling
	}
}
