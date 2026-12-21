package exportpdf

import (
	"bytes"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
)

func h98ProofHasImage(images map[string][]byte, want []byte) bool {
	for _, data := range images {
		if bytes.Equal(data, want) {
			return true
		}
	}
	return false
}

func h98RunDifferential(t *testing.T, label string, source, font []byte) (legacyProof, irProof Proof, legacyText, irText string) {
	t.Helper()
	options := Options{Preset: "academic", Header: true, FooterPageNumbers: false, IncludeTOC: true, Title: "等价测试"}
	var blocks []exporthtml.PDFBlock
	safe, vectors, err := exporthtml.MarkdownForPDFSourcesOnly(source, h98NoImages, &blocks)
	if err != nil {
		t.Fatalf("%s: legacy sources: %v", label, err)
	}
	legacyOpts := options
	legacyOpts.Proof = &legacyProof
	legacyOpts.sourceBlocks = blocks
	legacyData, err := renderDocument(safe, font, vectors, legacyOpts)
	if err != nil {
		t.Fatalf("%s: legacy render: %v", label, err)
	}
	doc, err := exporthtml.CompileMarkdownForPDF(source, h98NoImages, true)
	if err != nil {
		t.Fatalf("%s: IR compile: %v", label, err)
	}
	irOpts := options
	irOpts.Proof = &irProof
	irData, err := RenderIR(doc, font, irOpts)
	if err != nil {
		t.Fatalf("%s: IR render: %v", label, err)
	}
	compareProofs(t, label, irProof, legacyProof)
	legacyText, irText = pdfText(t, legacyData), pdfText(t, irData)
	if len(irText) == 0 || irText != legacyText {
		t.Fatalf("%s: PDF text mismatch: ir=%d legacy=%d equal=%v", label, len(irText), len(legacyText), irText == legacyText)
	}
	return legacyProof, irProof, legacyText, irText
}

func TestH98CorpusCoversCenteredHeadingAndBlockMath(t *testing.T) {
	doc, err := exporthtml.CompileMarkdownForPDF([]byte(h98Markdown()), h98NoImages, true)
	if err != nil {
		t.Fatal(err)
	}
	if !domContainsSubstring(doc.DocRoot, "markstack-centered-heading") {
		t.Fatal("corpus did not exercise the centered heading marker branch")
	}
	hasDisplayMath := false
	for _, vector := range doc.Vectors {
		if vector.Math && !vector.Inline && strings.Contains(vector.Body, "\\sum") {
			hasDisplayMath = true
		}
	}
	if !hasDisplayMath {
		t.Fatal("corpus did not exercise block-level math")
	}
}

func TestH98RawHTMLAppendixLineEndingDifferential(t *testing.T) {
	font := testFont(t)
	cases := []struct {
		name   string
		source string
	}{
		{"lf", "正文\n\n<script>\nline1\nline2\n</script>\n"},
		{"crlf", "正文\r\n\r\n<script>\r\nline1\r\nline2\r\n</script>\r\n"},
		{"cr", "正文\n\n<script>\rline1\rline2\r</script>\r"},
		{"leading-newline", "正文\n\n<script>\n\nline1\nline2\n</script>\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, irText := h98RunDifferential(t, tc.name, []byte(tc.source), font)
			if !strings.Contains(irText, "原始 HTML（未执行）") || !strings.Contains(irText, "line1") || strings.Contains(irText, "\r") {
				t.Fatalf("%s: appendix text not normalized: %q", tc.name, irText)
			}
		})
	}
}
