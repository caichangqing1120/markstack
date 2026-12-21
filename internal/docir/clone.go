package docir

import htmlnode "golang.org/x/net/html"

// CloneDOM deep-copies the DOM tree and attribute slices so callers can run
// in-place text transforms (emoji fallback, codepoint labels, key labels)
// without mutating the shared master document. Images and Vectors are shared
// read-only.
func (d *Document) CloneDOM() *Document {
	if d == nil {
		return nil
	}
	cloned := &Document{
		Images:            d.Images,
		Vectors:           d.Vectors,
		PDFBlocks:         d.PDFBlocks,
		ContainsPageAlias: d.ContainsPageAlias,
		IsMarkdown:        d.IsMarkdown,
	}
	nodes := make(map[*htmlnode.Node]*htmlnode.Node)
	root := d.DocRoot
	if root == nil {
		root = d.Main
	}
	cloned.DocRoot = cloneNode(root, nodes)
	if d.Main != nil {
		cloned.Main = nodes[d.Main]
	}
	if cloned.Main == nil && cloned.DocRoot != nil && cloned.DocRoot == nodes[root] && d.DocRoot == nil {
		cloned.Main = cloned.DocRoot
	}
	return cloned
}

// CloneDOM is the package-level form of (*Document).CloneDOM.
func CloneDOM(d *Document) *Document { return d.CloneDOM() }

func cloneNode(node *htmlnode.Node, nodes map[*htmlnode.Node]*htmlnode.Node) *htmlnode.Node {
	if node == nil {
		return nil
	}
	copied := &htmlnode.Node{
		Type:      node.Type,
		DataAtom:  node.DataAtom,
		Data:      node.Data,
		Namespace: node.Namespace,
	}
	if len(node.Attr) > 0 {
		copied.Attr = make([]htmlnode.Attribute, len(node.Attr))
		copy(copied.Attr, node.Attr)
	}
	nodes[node] = copied
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		copied.AppendChild(cloneNode(child, nodes))
	}
	return copied
}
