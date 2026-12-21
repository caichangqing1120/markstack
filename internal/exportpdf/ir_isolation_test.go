package exportpdf

import (
	"bytes"
	"crypto/sha256"
	"os"
	"reflect"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/docir"
	"markstack/internal/exporthtml"
)

type h99Snapshot struct {
	dom     string
	images  map[string][32]byte
	vectors int
	blocks  int
}

func h99TakeSnapshot(t *testing.T, doc *docir.Document) h99Snapshot {
	t.Helper()
	var buf bytes.Buffer
	if err := htmlnode.Render(&buf, doc.DocRoot); err != nil {
		t.Fatal(err)
	}
	images := make(map[string][32]byte, len(doc.Images))
	for id, asset := range doc.Images {
		images[id] = sha256.Sum256(asset.Data)
	}
	return h99Snapshot{dom: buf.String(), images: images, vectors: len(doc.Vectors), blocks: len(doc.PDFBlocks)}
}

func h99AssertSnapshot(t *testing.T, label string, doc *docir.Document, want h99Snapshot) {
	t.Helper()
	got := h99TakeSnapshot(t, doc)
	if got.dom != want.dom {
		t.Fatalf("%s: master DOM drifted", label)
	}
	if !reflect.DeepEqual(got.images, want.images) {
		t.Fatalf("%s: master image digests drifted", label)
	}
	if got.vectors != want.vectors || got.blocks != want.blocks {
		t.Fatalf("%s: master vectors/blocks drifted: %d/%d want %d/%d", label, got.vectors, got.blocks, want.vectors, want.blocks)
	}
}

func h99ProofText(proof Proof) string {
	var b strings.Builder
	for _, page := range proof.Pages {
		for _, item := range page {
			b.WriteString(item.Text)
		}
	}
	return b.String()
}

func TestH99RenderIsolationAndMasterSnapshot(t *testing.T) {
	font := testFont(t)
	images := map[string][]byte{"img/a.png": encodeTestImage(t, "png", 48, 32)}
	load := func(name string) ([]byte, error) {
		if data, ok := images[name]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	source := []byte("# 标题 ✅\n\n正文 ⌘ 符号。\n\n![图](img/a.png)\n\n脚注[^1]。\n\n[^1]: 脚注内容。\n")
	doc, err := exporthtml.CompileMarkdownForPDF(source, load, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Images) == 0 || len(doc.PDFBlocks) == 0 {
		t.Fatalf("compiled master incomplete: images=%d blocks=%d", len(doc.Images), len(doc.PDFBlocks))
	}
	snapshot := h99TakeSnapshot(t, doc)

	baseOpts := Options{Preset: "standard", Title: "隔离测试"}
	var baseProof Proof
	baseOpts.Proof = &baseProof
	baseData, err := RenderIR(doc, font, baseOpts)
	if err != nil {
		t.Fatal(err)
	}
	h99AssertSnapshot(t, "after default render", doc, snapshot)

	// FallbackEmoji transforms the render clone without touching the master.
	var emojiProof Proof
	emojiOpts := baseOpts
	emojiOpts.FallbackEmoji = true
	emojiOpts.Proof = &emojiProof
	if _, err := RenderIR(doc, font, emojiOpts); err != nil {
		t.Fatal(err)
	}
	emojiText := h99ProofText(emojiProof)
	if !strings.Contains(emojiText, "✓") || strings.Contains(emojiText, "✅") {
		t.Fatalf("FallbackEmoji did not transform emoji: %q", emojiText)
	}
	h99AssertSnapshot(t, "after FallbackEmoji", doc, snapshot)

	// CodepointLabels transforms supplementary characters on a clone only.
	codeDoc, err := exporthtml.CompileMarkdownForPDF([]byte("正文 𝄞 符号。\n"), h98NoImages, true)
	if err != nil {
		t.Fatal(err)
	}
	codeSnapshot := h99TakeSnapshot(t, codeDoc)
	var codeProof Proof
	codeOpts := Options{Preset: "standard", Title: "隔离测试", Repairs: Repairs{CodepointLabels: true}, Proof: &codeProof}
	if _, err := RenderIR(codeDoc.CloneDOM(), font, codeOpts); err != nil {
		t.Fatal(err)
	}
	codeText := h99ProofText(codeProof)
	if !strings.Contains(codeText, "[U+1D11E]") || strings.Contains(codeText, "𝄞") {
		t.Fatalf("CodepointLabels did not transform supplementary rune: %q", codeText)
	}
	h99AssertSnapshot(t, "after CodepointLabels clone", codeDoc, codeSnapshot)
	var codeBaseProof Proof
	codeBaseOpts := Options{Preset: "standard", Proof: &codeBaseProof}
	_, codeBaseErr := RenderIR(codeDoc, font, codeBaseOpts)
	h99AssertSnapshot(t, "after supplementary default render", codeDoc, codeSnapshot)

	// KeyLabels replaces modifier symbols on the clone only.
	var keyProof Proof
	keyOpts := baseOpts
	keyOpts.Repairs = Repairs{KeyLabels: map[rune]bool{'⌘': true}}
	keyOpts.Proof = &keyProof
	if _, err := RenderIR(doc, font, keyOpts); err != nil {
		t.Fatal(err)
	}
	keyText := h99ProofText(keyProof)
	if !strings.Contains(keyText, "Cmd") {
		t.Fatalf("KeyLabels did not transform shortcut rune: %q", keyText)
	}
	h99AssertSnapshot(t, "after KeyLabels", doc, snapshot)

	// ExtraHTML appends template content to the clone only.
	var extraProof Proof
	extraOpts := baseOpts
	extraOpts.Template = PageTemplate{ExtraHTML: "<p>附录补充</p>"}
	extraOpts.Proof = &extraProof
	if _, err := RenderIR(doc, font, extraOpts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h99ProofText(extraProof), "附录补充") {
		t.Fatalf("ExtraHTML was not rendered: %q", h99ProofText(extraProof))
	}
	h99AssertSnapshot(t, "after ExtraHTML", doc, snapshot)

	// Exercise CodepointLabels and footnote backlink normalization on a clone
	// of the same master document (no-op for BMP content, still isolated).
	normClone := doc.CloneDOM()
	exporthtml.NormalizePublicationFootnoteBacklinks(normClone.Main)
	var normProof Proof
	normOpts := baseOpts
	normOpts.Repairs = Repairs{CodepointLabels: true}
	normOpts.Proof = &normProof
	if _, err := RenderIR(normClone, font, normOpts); err != nil {
		t.Fatal(err)
	}
	h99AssertSnapshot(t, "after CodepointLabels+footnote clone", doc, snapshot)

	// NormalizePublicationFootnoteBacklinks mutates only the clone it is
	// applied to; the original document keeps its backref text.
	anchor := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.A, Data: "a", Attr: []htmlnode.Attribute{{Key: "class", Val: "footnote-backref"}, {Key: "href", Val: "#fnref:1"}}}
	anchor.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: "↩︎"})
	fnPara := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.P, Data: "p"}
	fnPara.AppendChild(anchor)
	fnMain := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Main, Data: "main"}
	fnMain.AppendChild(fnPara)
	fnRoot := &htmlnode.Node{Type: htmlnode.DocumentNode}
	fnRoot.AppendChild(fnMain)
	footnoteDoc := &docir.Document{DocRoot: fnRoot, Main: fnMain, Images: map[string]docir.ImageAsset{}}
	footnoteClone := footnoteDoc.CloneDOM()
	exporthtml.NormalizePublicationFootnoteBacklinks(footnoteClone.Main)
	if text := h99NodeText(footnoteClone.Main); text != "[back]" {
		t.Fatalf("clone backlink was not normalized: %q", text)
	}
	if text := h99NodeText(footnoteDoc.Main); text != "↩︎" {
		t.Fatalf("NormalizePublicationFootnoteBacklinks mutated the original: %q", text)
	}
	var fnCloneProof Proof
	if _, err := RenderIR(footnoteClone, font, Options{Preset: "standard", Proof: &fnCloneProof}); err != nil {
		t.Fatal(err)
	}
	var fnMasterProof Proof
	if _, err := RenderIR(footnoteDoc, font, Options{Preset: "standard", Proof: &fnMasterProof}); err != nil {
		t.Fatal(err)
	}
	if text := h99NodeText(footnoteDoc.Main); text != "↩︎" {
		t.Fatalf("rendering mutated the original backlink: %q", text)
	}
	if !strings.Contains(h99ProofText(fnCloneProof), "[back]") {
		t.Fatalf("normalized backlink text was not rendered: %q", h99ProofText(fnCloneProof))
	}
	if !strings.Contains(h99ProofText(fnMasterProof), "↩︎") {
		t.Fatalf("original backlink text was not rendered: %q", h99ProofText(fnMasterProof))
	}

	// Default render after all transforms must match the pre-transform output.
	h99AssertSnapshot(t, "after all transforms", doc, snapshot)
	var afterProof Proof
	afterOpts := baseOpts
	afterOpts.Proof = &afterProof
	afterData, err := RenderIR(doc, font, afterOpts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterProof, baseProof) {
		t.Fatal("default proof drifted after isolation transforms")
	}
	if len(afterData) == 0 || len(baseData) == 0 {
		t.Fatal("default render produced empty output")
	}
	h99AssertSnapshot(t, "after final default render", doc, snapshot)
	var codeAfterProof Proof
	codeAfterOpts := Options{Preset: "standard", Proof: &codeAfterProof}
	_, codeAfterErr := RenderIR(codeDoc, font, codeAfterOpts)
	if (codeBaseErr == nil) != (codeAfterErr == nil) || codeBaseErr != nil && codeBaseErr.Error() != codeAfterErr.Error() {
		t.Fatalf("supplementary default render error drifted: %v -> %v", codeBaseErr, codeAfterErr)
	}
	if codeBaseErr == nil && !reflect.DeepEqual(codeAfterProof, codeBaseProof) {
		t.Fatal("supplementary default proof drifted after isolation transforms")
	}
	h99AssertSnapshot(t, "after final supplementary default render", codeDoc, codeSnapshot)
}

func h99NodeText(node *htmlnode.Node) string {
	var b strings.Builder
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n.Type == htmlnode.TextNode {
			b.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return b.String()
}
