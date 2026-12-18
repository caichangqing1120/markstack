package exportpdf

import (
	"bytes"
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
