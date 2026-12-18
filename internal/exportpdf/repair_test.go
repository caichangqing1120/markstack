package exportpdf

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPublicationRepairRespectsCodeAndKeyLabels(t *testing.T) {
	for _, lang := range []string{"", "go"} {
		code := "var key = " + strings.Repeat("i", 130) + " + 2"
		source := []byte("快捷键 ⌃ 和 ⌥\n\n~~~" + lang + "\n" + code + "\n~~~\n\n~~~\n⌃\n~~~\n")
		original := bytes.Clone(source)
		var proof Proof
		opts := Options{Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{2: {CodeColumns: 72}}, KeyLabels: map[rune]bool{'⌃': true}}}
		data, err := RenderMarkdownWithOptions(source, nil, testFont(t), opts)
		if err != nil {
			t.Fatal(err)
		}
		if !proof.WrappedCode[2] || !bytes.Equal(source, original) {
			t.Fatal("missing code reflow or modified source")
		}
		var parts [4]string
		rows := map[float64]string{}
		for _, page := range proof.Pages {
			for _, op := range page {
				if op.Block < 1 || op.Block > 3 {
					continue
				}
				parts[op.Block] += op.Text
				if op.Block == 2 {
					rows[op.Y] += op.Text
				}
			}
		}
		for _, line := range rows {
			if utf8.RuneCountInString(line) > 72 {
				t.Errorf("long line: %q", line)
			}
		}
		if parts[0] != "" || !strings.Contains(parts[1], "Ctrl") || !strings.Contains(parts[1], "⌥") || parts[2] != code || parts[3] != "⌃" {
			t.Errorf("wrong PDF substitution %#v", parts)
		}
		pdf := inspectPDF(t, data)
		if !strings.Contains(strings.Join(pdf.pageTexts[0], ""), "Ctrl") {
			t.Error("proof change missing from exported PDF")
		}
	}
}

func TestPublicationRepairMovesHeadingWithBody(t *testing.T) {
	var proof Proof
	source := []byte("Intro\n\n## Heading\n\nBody\n")
	_, err := RenderMarkdownWithOptions(source, nil, testFont(t), Options{Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{1: {BreakBefore: true}, 2: {BreakBefore: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(proof.Pages) != 2 {
		t.Fatalf("unexpected pages %d", len(proof.Pages))
	}
	for i, pg := range proof.Pages {
		for _, op := range pg {
			if op.Block > 0 && (op.Block == 1) != (i == 0) {
				t.Fatalf("block %d on page %d", op.Block, i+1)
			}
		}
	}
}

func TestPublicationRepairFitsTallMediaBelowHeading(t *testing.T) {
	var bitmap bytes.Buffer
	if err := png.Encode(&bitmap, image.NewGray(image.Rect(0, 0, 400, 1400))); err != nil {
		t.Fatal(err)
	}
	load := func(string) ([]byte, error) { return bitmap.Bytes(), nil }
	sequence := "~~~mermaid\nsequenceDiagram\n" + strings.Repeat("A->>B: step\n", 30) + "B-->>A: finish\n~~~\n"
	for _, tc := range []struct {
		name, paper, title, body string
		breakBlock               int
	}{
		{"diagram", "A4", "Sequence", sequence, 2},
		{"break on diagram", "A4", "Sequence", sequence, 3},
		{"wrapped title", "A5", strings.Repeat("标题与图一起排版", 6), sequence, 2},
		{"image", "Letter", "Tall image", "![photo](photo.png)\n", 2},
		{"break on image", "Letter", "Tall image", "![photo](photo.png)\n", 3},
		{"image caption", "A4", "Tall image", "![photo](photo.png) Figure caption\n", 2},
		{"wrapped caption", "A4", "Tall image", "![photo](photo.png) " + strings.Repeat("分页后的图注", 13) + "EndCaption\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte("Intro\n\n## " + tc.title + "\n\n" + tc.body)
			var proof Proof
			opts := Options{Paper: tc.paper, Proof: &proof, Header: true, FooterPageNumbers: true,
				Repairs: Repairs{Blocks: map[int]BlockRepair{tc.breakBlock: {BreakBefore: true}}}}
			data, err := RenderMarkdownWithOptions(src, load, testFont(t), opts)
			if err != nil {
				t.Fatal(err)
			}
			pdf := inspectPDF(t, data)
			if len(proof.Pages) != 2 || len(pdf.pages) != 2 {
				t.Fatalf("heading and media need one page together, proof=%d PDF=%d", len(proof.Pages), len(pdf.pages))
			}
			var titleBottom float64
			var media int
			for _, op := range proof.Pages[1] {
				if op.Heading {
					titleBottom = op.Y
				}
				if op.Scene == nil && op.Image == "" {
					continue
				}
				media++
				ratio := 400.0 / 1400
				if op.Scene != nil {
					ratio = op.Scene.Width / op.Scene.Height
				}
				if titleBottom == 0 || op.Y <= titleBottom || op.Y+op.H > proof.Height-18+.01 || op.H < proof.Height/2 || math.Abs(op.W/op.H-ratio) > .001 {
					t.Fatalf("bad media bounds after heading at %.2f: y=%.2f w=%.2f h=%.2f", titleBottom, op.Y, op.W, op.H)
				}
			}
			text := strings.Join(pdf.pageTexts[1], "")
			if tc.name == "image caption" && !strings.Contains(text, "Figure caption") {
				t.Fatalf("caption missing from the figure page: %q", text)
			}
			if tc.name == "wrapped caption" && !strings.Contains(text, "EndCaption") {
				t.Fatalf("wrapped caption missing from the figure page: %q", text)
			}
			if media != 1 || !strings.Contains(text, tc.title) || (tc.body == sequence && !strings.Contains(text, "finish")) || (tc.body != sequence && len(pdf.images[1]) != 1) {
				t.Fatalf("missing title or content on page two: %q", text)
			}
		})
	}
}

func TestKeepWithFiguresDoesNotResizeUnrelatedMedia(t *testing.T) {
	var bitmap bytes.Buffer
	if err := png.Encode(&bitmap, image.NewGray(image.Rect(0, 0, 400, 1400))); err != nil {
		t.Fatal(err)
	}
	load := func(string) ([]byte, error) { return bitmap.Bytes(), nil }
	for _, body := range []string{"Body first. ![image](photo.png)", "- Nested ![image](photo.png)"} {
		var proof Proof
		src := []byte("Intro\n\n## Heading\n\n" + body)
		if _, err := RenderMarkdownWithOptions(src, load, testFont(t), Options{Proof: &proof, KeepWithFigures: true}); err != nil {
			t.Fatal(err)
		}
		if len(proof.Pages) != 2 {
			t.Errorf("%q was shrunk as if adjacent to the heading", body)
		}
	}
}

func TestPublicationRepairKeepsLiteralKeys(t *testing.T) {
	source := []byte("按 ⌃。\n\n示例 `⌃` 和 [⌃](https://example.org)。\n\n~~~\n⌃\n~~~\n")
	var proof Proof
	opts := Options{Proof: &proof, Repairs: Repairs{KeyLabels: map[rune]bool{'⌃': true}}}
	data, err := RenderMarkdownWithOptions(source, nil, testFont(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	pdf := inspectPDF(t, data)
	text := strings.Join(pdf.pageTexts[0], "")
	if strings.Count(text, "Ctrl") != 1 || strings.Count(text, "⌃") != 3 {
		t.Fatalf("only ordinary prose can use key labels: %q", text)
	}
}

func TestPublicationRepairDoesNotLeaveHeadingBehind(t *testing.T) {
	source := []byte(strings.Repeat("Line\n", 39) + "\n## Heading\n\nFirst\nLast\n")
	for _, repair := range []BlockRepair{{Balance: true}, {BreakBefore: true}} {
		var proof Proof
		opts := Options{Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{3: repair}}}
		if _, err := RenderMarkdownWithOptions(source, nil, testFont(t), opts); err != nil {
			t.Fatal(err)
		}
		if len(proof.Pages) != 2 {
			t.Fatalf("expected two pages, got %d", len(proof.Pages))
		}
		for _, op := range proof.Pages[0] {
			if op.Block >= 2 {
				t.Errorf("%+v left %q behind on the previous page", repair, op.Text)
			}
		}
	}
}

func TestPublicationRepairBalancesParagraphAcrossPages(t *testing.T) {
	var proof Proof
	source := []byte(strings.Repeat("Line\n", 43) + "Last line\n")
	_, err := RenderMarkdownWithOptions(source, nil, testFont(t), Options{Proof: &proof})
	if err != nil || len(proof.Pages) != 2 || len(proof.Pages[1]) != 1 {
		t.Fatalf("expected one orphan before correction, pages=%d, err=%v", len(proof.Pages), err)
	}
	opts := Options{Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{1: {Balance: true}}}}
	data, err := RenderMarkdownWithOptions(source, nil, testFont(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(proof.Pages) != 2 {
		t.Fatalf("expected 2 pages, got %d", len(proof.Pages))
	}
	pdf := inspectPDF(t, data)
	for i, pg := range proof.Pages {
		count := 0
		for _, op := range pg {
			if !op.Running && op.Text != "" {
				count++
			}
		}
		if count < 2 || len(pdf.pageTexts[i]) < 2 {
			t.Errorf("isolated line on %d: proof=%d PDF=%d", i+1, count, len(pdf.pageTexts[i]))
		}
	}
}
