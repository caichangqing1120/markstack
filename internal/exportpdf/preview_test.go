package exportpdf

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestExperiencePublicationPDFProof(t *testing.T) {
	font := testFont(t)
	var asset bytes.Buffer
	if err := png.Encode(&asset, image.NewGray(image.Rect(0, 0, 48, 24))); err != nil {
		t.Fatal(err)
	}
	original := []byte("# 标题\n\n" + strings.Repeat("Body text.\n\n", 58) + "\n## 第二章\n\n**重点** $a+b$\n\n![图](a.png)\n")
	var proof Proof
	data, err := RenderMarkdownWithOptions(original, func(string) ([]byte, error) { return asset.Bytes(), nil }, font, Options{Paper: "Letter", MarginMM: 22, BodyPt: 12, FooterPageNumbers: true, Proof: &proof})
	if err != nil {
		t.Fatal(err)
	}
	pdf := inspectPDF(t, data)
	if len(proof.Pages) != len(pdf.pages) || len(pdf.pages) < 2 || math.Abs(proof.Width-215.9) > .1 || math.Abs(proof.Height-279.4) > .1 {
		t.Fatalf("pages %d/%d paper %v %v", len(proof.Pages), len(pdf.pages), proof.Width, proof.Height)
	}
	var caption, img, vector, emphasis bool
	for i, page := range proof.Pages {
		var texts []string
		for _, op := range page {
			switch {
			case op.Text != "":
				texts = append(texts, op.Text)
				if op.Text == "Body text." && (op.X < 22 || op.X > 24 || op.Size != 12) {
					t.Fatalf("bad margin or font %+v", op)
				}
				if op.Text == "标题" {
					caption = true
				}
				if op.Text == "重点" && op.Bold {
					emphasis = true
				}
			case op.Image != "":
				img = len(proof.Images[op.Image]) > 0
			case op.Scene != nil:
				vector = true
			}
		}
		if got, want := strings.Count(strings.Join(texts, ""), "Body text."), strings.Count(strings.Join(pdf.pageTexts[i], ""), "Body text."); got != want || !strings.Contains(strings.Join(texts, " "), strconv.Itoa(i+1)+" / "+strconv.Itoa(len(pdf.pages))) {
			t.Fatalf("page=%d count=%d/%d %q", i, got, want, texts)
		}
	}
	if !caption || !img || !vector || !emphasis {
		t.Fatalf("title=%v image=%v formula=%v bold=%v", caption, img, vector, emphasis)
	}
}

func TestExperiencePublicationInvalidPaper(t *testing.T) {
	for _, opt := range []Options{{Paper: "custom unbounded"}, {MarginMM: -2}, {BodyPt: math.Inf(1)}} {
		if _, err := RenderMarkdownWithOptions([]byte("Body"), nil, testFont(t), opt); err == nil {
			t.Fatalf("accepted %+v", opt)
		}
	}
}

func TestProofBackgroundBeforeBody(t *testing.T) {
	var proof Proof
	_, err := RenderMarkdownWithOptions([]byte(strings.Repeat("A long line with many words. ", 900)), nil, testFont(t), Options{Proof: &proof, Template: PageTemplate{CSS: "body{background:#fdfefe}"}})
	if err != nil || len(proof.Pages) < 2 {
		t.Fatalf("page count %d, %v", len(proof.Pages), err)
	}
	if proof.Paper != 0xfffdfefe {
		t.Fatalf("paper color %x", proof.Paper)
	}
	for n, page := range proof.Pages {
		for index, op := range page {
			if op.W == proof.Width && op.H == proof.Height && op.Fill != 0 && index != 0 {
				t.Fatalf("full-bleed paint after text on page %d item %d", n, index)
			}
		}
	}
}

func TestProofTruncationKeepsTotalPages(t *testing.T) {
	proof := Proof{itemCount: 299999, pageAlias: "{pages}"}
	proof.add(1, ProofItem{Text: "1 / {pages}", Running: true})
	proof.add(2, ProofItem{Text: "ignored"})
	proof.finish(674)
	if !proof.Truncated || proof.TotalPages != 674 || len(proof.Pages) != 1 || proof.Pages[0][0].Text != "1 / 674" {
		t.Fatalf("truncation lost total pages: %+v", proof)
	}
}

func TestProofDiagramMeasurementsSurviveTruncation(t *testing.T) {
	p := Proof{itemCount: 299999}
	p.recordDiagram(1, 1, 9.5, true)
	p.add(1, ProofItem{Block: 1})
	p.recordDiagram(2, 2, 6, true)
	p.add(2, ProofItem{Block: 2})
	p.recordDiagram(3, 2, 5, false)
	p.add(3, ProofItem{Block: 2})
	p.finish(3)
	if !p.Truncated || len(p.Pages) != 1 || len(p.Diagrams) != 2 || !p.Diagrams[0].Previewed || p.Diagrams[1].Previewed || p.Diagrams[1].Page != 3 || p.Diagrams[1].Pt != 5 {
		t.Fatalf("incorrect preflight metrics %+v", p.Diagrams)
	}
}
