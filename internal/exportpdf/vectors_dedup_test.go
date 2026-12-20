package exportpdf

import (
	"fmt"
	"strings"
	"testing"

	"markstack/internal/diagramrender"
	"markstack/internal/exporthtml"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

func TestPDFVectorsLaidOutOnceAndInvalidMermaidFallsBack(t *testing.T) {
	var src strings.Builder
	src.WriteString("# Vector Deduplication Verification\n\n")

	// 10 distinct LaTeX formulas (5 inline + 5 display).
	inlineFormulas := []string{
		`x_1 + y_1`,
		`\alpha^2 + \beta^2`,
		`\sqrt{a+b}`,
		`\frac{1}{n+1}`,
		`\sum_{i=1}^{k} i`,
	}
	displayFormulas := []string{
		`\frac{m}{n} + \sqrt{y}`,
		`\int_0^1 x^2 \, dx = \frac{1}{3}`,
		`\prod_{k=1}^{n} (1 + x_k)`,
		`\lim_{t \to \infty} \frac{1}{t} = 0`,
		`\mathbf{A}\mathbf{x} = \lambda \mathbf{x}`,
	}
	for i, f := range inlineFormulas {
		fmt.Fprintf(&src, "Inline %d: $%s$.\n\n", i+1, f)
	}
	for _, f := range displayFormulas {
		fmt.Fprintf(&src, "$$\n%s\n$$\n\n", f)
	}

	// 5 distinct valid Mermaid diagrams.
	validMermaids := []string{
		"flowchart LR\nA[Start] --> B[Finish]\n",
		"sequenceDiagram\nparticipant U as User\nparticipant S as Server\nU->>S: Request\nS-->>U: Response\n",
		"stateDiagram-v2\n[*] --> Idle\nIdle --> Running\nRunning --> [*]\n",
		"classDiagram\nclass Document\nclass Renderer\nDocument --> Renderer\n",
		"erDiagram\nAUTHOR ||--o{ BOOK : writes\n",
	}
	for _, m := range validMermaids {
		src.WriteString("```mermaid\n")
		src.WriteString(m)
		src.WriteString("```\n\n")
	}

	// 2 invalid Mermaid diagrams: one with an unknown header (caught at pre-check),
	// one with a known header but malformed body (caught once in prepareVectors).
	invalidHeaderMermaid := "notadiagram\nA --> B\n"
	invalidBodyMermaid := "pie\nA: 5\n"
	src.WriteString("```mermaid\n" + invalidHeaderMermaid + "```\n\n")
	src.WriteString("```mermaid\n" + invalidBodyMermaid + "```\n\n")

	// Also verify an unsupported math formula still falls back cleanly.
	src.WriteString("Unsupported inline $\\unknowncmd{z}$.\n")

	markdown := []byte(src.String())

	// Step 1: verify MarkdownForPDFSourcesOnly lays out zero intermediate scenes.
	_, deferredVecs, err := exporthtml.MarkdownForPDFSourcesOnly(markdown, nil, nil)
	if err != nil {
		t.Fatalf("MarkdownForPDFSourcesOnly: %v", err)
	}
	for i, v := range deferredVecs {
		if !v.Deferred || len(v.Scene.Ops) != 0 {
			t.Fatalf("vector %d was eagerly laid out in exporthtml: deferred=%v ops=%d", i, v.Deferred, len(v.Scene.Ops))
		}
		if v.Body == invalidHeaderMermaid {
			t.Fatalf("invalid-header mermaid should have stayed a code block in exporthtml")
		}
	}

	// Step 2: instrument PDF vector layout functions and verify each valid
	// formula and valid Mermaid diagram is laid out exactly once.
	mathCalls := make(map[string]int)
	diagramCalls := make(map[string]int)
	origMath := layoutMathFunc
	origDiagram := layoutDiagramFunc
	t.Cleanup(func() {
		layoutMathFunc = origMath
		layoutDiagramFunc = origDiagram
	})
	totalMathCalls := 0
	totalDiagramCalls := 0
	layoutMathFunc = func(source string, size float64, measure vectorrender.Measure) (vectorrender.Scene, error) {
		totalMathCalls++
		mathCalls[strings.TrimSpace(source)]++
		return origMath(source, size, measure)
	}
	layoutDiagramFunc = func(source string, measure vectorrender.Measure) (vectorrender.Scene, error) {
		totalDiagramCalls++
		diagramCalls[source]++
		return origDiagram(source, measure)
	}

	font := testFont(t)
	var newProof Proof
	pdfNew, err := RenderMarkdownWithOptions(markdown, nil, font, Options{Proof: &newProof})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions: %v", err)
	}

	for _, f := range append(inlineFormulas, displayFormulas...) {
		if got := mathCalls[f]; got != 1 {
			t.Errorf("formula %q laid out %d times, want 1", f, got)
		}
	}
	if totalMathCalls != len(inlineFormulas)+len(displayFormulas)+1 {
		t.Errorf("total math layout calls=%d, want %d (10 valid + 1 invalid)", totalMathCalls, len(inlineFormulas)+len(displayFormulas)+1)
	}
	for _, m := range validMermaids {
		if got := diagramCalls[m]; got != 1 {
			t.Errorf("valid mermaid %q laid out %d times, want 1", m, got)
		}
	}
	if totalDiagramCalls != len(validMermaids)+1 {
		t.Errorf("total diagram layout calls=%d, want %d (5 valid + 1 known-header invalid)", totalDiagramCalls, len(validMermaids)+1)
	}
	if got := diagramCalls[invalidHeaderMermaid]; got != 0 {
		t.Errorf("invalid-header mermaid laid out %d times, want 0", got)
	}
	if got := diagramCalls[invalidBodyMermaid]; got != 1 {
		t.Errorf("invalid-body mermaid laid out %d times, want 1", got)
	}

	// Verify both invalid Mermaid blocks remain code blocks and unsupported math degrades.
	inspectedNew := inspectPDF(t, pdfNew)
	allText := pdfText(t, pdfNew)
	for _, expected := range []string{"notadiagram", "pie", "A: 5", `\unknowncmd{z}`, "不支持的公式", "User", "Server"} {
		if !strings.Contains(allText, expected) {
			t.Errorf("PDF text missing %q", expected)
		}
	}

	// Step 3: differential equivalence against the legacy eager exporthtml path.
	layoutMathFunc = origMath
	layoutDiagramFunc = origDiagram
	var blocks []exporthtml.PDFBlock
	safeLegacy, legacyVecs, err := exporthtml.MarkdownForPDFWithSources(markdown, nil, &blocks)
	if err != nil {
		t.Fatalf("MarkdownForPDFWithSources: %v", err)
	}
	var legacyProof Proof
	pdfLegacy, err := renderDocument(safeLegacy, font, legacyVecs, Options{Proof: &legacyProof, sourceBlocks: blocks})
	if err != nil {
		t.Fatalf("renderDocument(legacy): %v", err)
	}
	inspectedLegacy := inspectPDF(t, pdfLegacy)
	if len(inspectedNew.pages) != len(inspectedLegacy.pages) {
		t.Fatalf("page count diverged: new=%d legacy=%d", len(inspectedNew.pages), len(inspectedLegacy.pages))
	}
	for i := range inspectedNew.pageTexts {
		got := strings.Join(inspectedNew.pageTexts[i], "\n")
		want := strings.Join(inspectedLegacy.pageTexts[i], "\n")
		if got != want {
			t.Errorf("page %d text diverged:\ngot:\n%s\nwant:\n%s", i+1, got, want)
		}
	}
	if len(newProof.Diagrams) != len(legacyProof.Diagrams) {
		t.Fatalf("diagram metrics diverged: new=%d legacy=%d", len(newProof.Diagrams), len(legacyProof.Diagrams))
	}
}

func TestPDFCompactDiagramSequenceSkipsPreLayout(t *testing.T) {
	src := "Intro\n\n## Workflow\n\n" + printSequence(30) + "## End\n\nDone.\n"
	diagramCalls := 0
	origDiagram := layoutDiagramFunc
	t.Cleanup(func() { layoutDiagramFunc = origDiagram })
	layoutDiagramFunc = func(source string, measure vectorrender.Measure) (vectorrender.Scene, error) {
		diagramCalls++
		return origDiagram(source, measure)
	}
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{
		IncludeTOC:        true,
		FooterPageNumbers: true,
		KeepWithFigures:   true,
		Proof:             &proof,
		Repairs:           Repairs{Blocks: map[int]BlockRepair{3: {CompactDiagram: true}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if diagramCalls != 0 {
		t.Fatalf("CompactDiagram sequence pre-laid out %d times, want 0 (handled directly by fitSequence)", diagramCalls)
	}
	if len(proof.Diagrams) != 1 || proof.Diagrams[0].Pt < 8 {
		t.Fatalf("unexpected sequence proof metrics: %+v", proof.Diagrams)
	}
	text := pdfText(t, data)
	if !strings.Contains(text, "M001") || !strings.Contains(text, "M030") || !strings.Contains(text, "Done.") {
		t.Fatal("missing sequence content in output PDF")
	}
}

func TestPDFDeferredVectorCodepointLabelsAndBudget(t *testing.T) {
	// Invalid Mermaid and unsupported math containing supplementary codepoints
	// must still honor CodepointLabels when downgraded in prepareVectors.
	src := []byte("```mermaid\npie\n🚀: 5\n```\n\n$\\unknowncmd{🚀}$\n")
	data, err := RenderMarkdownWithOptions(src, nil, testFont(t), Options{
		Repairs: Repairs{CodepointLabels: true},
	})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions with CodepointLabels: %v", err)
	}
	text := pdfText(t, data)
	if strings.Count(text, "[U+1F680]") != 2 {
		t.Fatalf("expected 2 codepoint labels for downgraded vectors, got text: %q", text)
	}

	// Verify vector budget guardrail still rejects excessive contour scenes.
	origMath := layoutMathFunc
	t.Cleanup(func() { layoutMathFunc = origMath })
	layoutMathFunc = func(source string, size float64, measure vectorrender.Measure) (vectorrender.Scene, error) {
		scene, err := origMath(source, size, measure)
		if err != nil {
			return scene, err
		}
		// Simulate a massive contour scene exceeding the 32 MiB budget.
		big := make([]vectorrender.Point, 2<<20+1)
		scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Text, Text: "X", Points: big})
		return scene, nil
	}
	if _, err := RenderMarkdown([]byte("$$x+y$$\n"), nil, testFont(t)); err != ErrTooLarge {
		t.Fatalf("expected ErrTooLarge for oversized vector scene, got %v", err)
	}
}

// Keep explicit imports referenced cleanly even if hooks are refactored.
var (
	_ = mathrender.Layout
	_ = diagramrender.Layout
)
