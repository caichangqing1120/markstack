package exportpdf

import (
	"fmt"
	"strings"
	"testing"
)

func printSequence(n int) string {
	var buf strings.Builder
	buf.WriteString("~~~mermaid\nsequenceDiagram\nautonumber\nactor Client\nparticipant Server\nparticipant Task\nparticipant Data\nparticipant Cache\nparticipant Jobs\nalt active\npar primary\nloop page\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&buf, "Client->>Server: M%03d\n", i)
	}
	buf.WriteString("end\nand background\nServer->>Task: submit\nend\nelse failed\nServer-->>Client: reject\nend\n~~~\n\n")
	return buf.String()
}

func TestDiagramFitPrintsCompleteSequenceAcrossSheets(t *testing.T) {
	src := "Intro\n\n## Workflow\n\n" + printSequence(54) + "## End\n\nDone.\n"
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{IncludeTOC: true, FooterPageNumbers: true, KeepWithFigures: true, Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{3: {CompactDiagram: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(proof.Diagrams) != 1 || proof.Diagrams[0].Pt < 8 || !proof.Diagrams[0].Previewed {
		t.Fatalf("unreadable sequence: %+v", proof.Diagrams)
	}
	doc := inspectPDF(t, data)
	var parts int
	var text strings.Builder
	for i, page := range proof.Pages {
		title := false
		for _, item := range page {
			if item.Heading && item.Block == 2 {
				title = true
			}
			if item.Block == 3 && item.Scene != nil {
				if parts == 0 && !title {
					t.Fatal("first part lost heading")
				}
				if item.X < 17.9 || item.Y < 17.9 || item.X+item.W > proof.Width-17.9 || item.Y+item.H > proof.Height-17.9 {
					t.Fatalf("outside print area at %d", i)
				}
				parts++
			}
		}
		text.WriteString(strings.Join(doc.pageTexts[i], "\n"))
	}
	if len(doc.pageTexts) != len(proof.Pages) || parts < 2 || parts > 5 || strings.Count(text.String(), "Client") != parts || !strings.Contains(text.String(), "Done.") {
		t.Fatal("missing participants or trailing text", parts, len(doc.pageTexts))
	}
	for i := 1; i <= 54; i++ {
		if strings.Count(text.String(), fmt.Sprintf("M%03d", i)) != 1 {
			t.Fatalf("missing or repeated message %d", i)
		}
	}
}

func TestDiagramLandscapePreservesPortraitNeighborsAndFooter(t *testing.T) {
	src := "# Intro\n\nOpening.\n\n## Wide\n\n" + printSequence(13) + "## Closing\n\nTail.\n"
	for _, paper := range []string{"A4", "A5", "Letter"} {
		t.Run(paper, func(t *testing.T) {
			var proof Proof
			data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Paper: paper, IncludeTOC: true, Header: true, FooterPageNumbers: true, Title: "Document", KeepWithFigures: true, Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{4: {CompactDiagram: true, Orientation: DiagramLandscape}}}})
			if err != nil {
				t.Fatal(err)
			}
			if len(proof.Diagrams) != 1 || !proof.Diagrams[0].Landscape || proof.Diagrams[0].Pt < 8 {
				t.Fatal(proof.Diagrams)
			}
			m := proof.Diagrams[0]
			doc := inspectPDF(t, data)
			if len(doc.pages) < 3 || len(doc.pages) != len(proof.Pages) || m.FirstPage != 2 || m.LastPage != len(doc.pages)-1 {
				t.Fatal("wrong landscape range", m, len(doc.pages))
			}
			for i, page := range proof.Pages {
				w, h := proof.PageSize(i)
				wide := i+1 >= m.FirstPage && i+1 <= m.LastPage
				if (w > h) != wide {
					t.Fatalf("p%d %v × %v", i+1, w, h)
				}
				var footer bool
				for _, item := range page {
					if item.Y+item.H > h+.02 || item.X+item.W > w+.02 {
						t.Fatal("outside page", i, item.X, item.Y, w, h)
					}
					if item.Running && strings.Contains(item.Text, " / ") && item.Y > h-15 {
						footer = true
					}
				}
				if !footer {
					t.Fatal("missing footer", i)
				}
			}
			if !strings.Contains(strings.Join(doc.pageTexts[1], ""), "Wide") || !strings.Contains(strings.Join(doc.pageTexts[len(doc.pages)-1], ""), "Tail.") {
				t.Fatal("lost heading or body")
			}
		})
	}
}

func TestDiagramLandscapeFirstAndLastPageNoBlankSheet(t *testing.T) {
	for _, prefix := range []string{"", "## Heading\n\n", "# Intro\n\nText.\n\n## Heading\n\n"} {
		var proof Proof
		block := strings.Count(prefix, "\n\n") + 1
		src := prefix + printSequence(14)
		data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Proof: &proof, KeepWithFigures: true, Repairs: Repairs{Blocks: map[int]BlockRepair{block: {CompactDiagram: true, Orientation: DiagramLandscape}}}})
		if err != nil {
			t.Fatal(err)
		}
		doc := inspectPDF(t, data)
		if len(proof.Diagrams) != 1 || !proof.Diagrams[0].Landscape || proof.Diagrams[0].LastPage != len(doc.pages) {
			t.Fatal("diagram not landscape", proof.Diagrams)
		}
		for _, pg := range doc.pageTexts {
			if len(pg) == 0 {
				t.Fatal("blank sheet")
			}
		}
	}
}

func TestDiagramFitMixedWideTableKeepsSheetSizeAndRows(t *testing.T) {
	var src strings.Builder
	src.WriteString("# Intro\n\nText\n\n## Records\n\n| Name |" + strings.Repeat(" V |", 11) + "\n|---|" + strings.Repeat("---|", 11) + "\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&src, "| R%03d |%s\n", i, strings.Repeat(" 88 |", 11))
	}
	src.WriteString("\n## Finish\n\nTheEnd\n")
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(src.String()), nil, testFont(t), Options{Proof: &proof, IncludeTOC: true, Repairs: Repairs{Blocks: map[int]BlockRepair{4: {LandscapeTable: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	m := proof.Tables[4]
	if !m.Landscape || !m.Previewed || m.FirstPage != 2 || m.LastPage <= 2 || m.Columns != 12 || m.ColumnWidth < 20 {
		t.Fatalf("wrong table projection %+v", m)
	}
	doc := inspectPDF(t, data)
	var full strings.Builder
	for i, pg := range doc.pageTexts {
		w, h := proof.PageSize(i)
		if (w > h) != (i >= m.FirstPage-1 && i < m.LastPage) {
			t.Fatal("wrong sheet orientation", i, w, h)
		}
		full.WriteString(strings.Join(pg, ""))
	}
	for i := 0; i < 80; i++ {
		if strings.Count(full.String(), fmt.Sprintf("R%03d", i)) != 1 {
			t.Fatal("missing or duplicated row", i)
		}
	}
	if !strings.Contains(full.String(), "TheEnd") {
		t.Fatal("lost trailing text")
	}
}

func TestDiagramLandscapeFollowsStackedAndWrappedHeadings(t *testing.T) {
	for _, toc := range []bool{false, true} {
		for _, kind := range []string{"sequence", "table"} {
			t.Run(fmt.Sprintf("%s-toc-%t", kind, toc), func(t *testing.T) {
				var proof Proof
				title := "# Appendix\n\n## Context\n\n### " + strings.Repeat("Long heading ", 23) + "\n\n"
				tail := printSequence(42)
				rule := BlockRepair{CompactDiagram: true, Orientation: DiagramLandscape}
				if kind == "table" {
					rule = BlockRepair{LandscapeTable: true}
					tail = "| ColName |" + strings.Repeat(" Amount |", 10) + "\n|---|" + strings.Repeat("---|", 10) + "\n" + strings.Repeat("| A |"+strings.Repeat(" 100 |", 10)+"\n", 66)
				}
				data, err := RenderMarkdownWithOptions([]byte(title+tail), nil, testFont(t), Options{IncludeTOC: toc, Proof: &proof, KeepWithFigures: true, FooterPageNumbers: true, Repairs: Repairs{Blocks: map[int]BlockRepair{4: rule}}})
				if err != nil {
					t.Fatal(err)
				}
				pages := inspectPDF(t, data).pageTexts
				first := 0
				if toc {
					first = 1
				}
				w, h := proof.PageSize(first)
				if w <= h {
					t.Errorf("first heading not on landscape sheet, %.2f x %.2f", w, h)
				}
				occupied := map[int]int{}
				for i, pg := range proof.Pages {
					for _, item := range pg {
						if item.Block > 0 && !item.Running {
							if _, ok := occupied[item.Block]; !ok {
								occupied[item.Block] = i
							}
						}
					}
				}
				for block := 1; block <= 4; block++ {
					if pg, ok := occupied[block]; !ok || pg != first {
						t.Errorf("block %d missing or displaced to page %d, expected %d", block, pg+1, first+1)
					}
				}
				if kind == "sequence" && (len(proof.Diagrams) != 1 || proof.Diagrams[0].Pt < 8) {
					t.Error("wrapped heading caused unreadable first part", proof.Diagrams)
				}
				if kind == "table" {
					for i := first; i < len(pages); i++ {
						if strings.Count(strings.Join(pages[i], ""), "ColName") != 1 {
							t.Errorf("missing header on sheet %d", i+1)
						}
					}
				}
			})
		}
	}
}

func TestDiagramFitGroupedFlowOnSmallSheet(t *testing.T) {
	src := "## Pipeline\n\n~~~mermaid\nflowchart TB\nsubgraph Intake\nA[Open] --> B[Scan]\nB --> C[Read]\nend\nC --> D[Process]\nsubgraph Archive\nD --> E[Check]\nE --> F[Send]\nF --> G[Save]\nG --> H[Done]\nend\n~~~\n"
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Paper: "A5", Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{2: {CompactDiagram: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(proof.Diagrams) != 1 || proof.Diagrams[0].Pt < 8 {
		t.Fatal("small group labels", proof.Diagrams)
	}
	doc := inspectPDF(t, data)
	for _, label := range []string{"Intake", "Open", "Scan", "Read", "Process", "Archive", "Check", "Send", "Save", "Done"} {
		if strings.Count(strings.Join(doc.pageTexts[0], ""), label) != 1 {
			t.Fatalf("missing or duplicated %s", label)
		}
	}
}

func TestTableFitRejectsSingleCharacterWrapping(t *testing.T) {
	src := "|" + strings.Repeat(" 长标题 |", 29) + "\n|" + strings.Repeat("---|", 29) + "\n|" + strings.Repeat(" 这是中文 |", 29) + "\n"
	var proof Proof
	_, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{1: {LandscapeTable: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	if m := proof.Tables[1]; !m.Landscape || m.FitsLandscape() {
		t.Fatal("wrapped CJK columns still require review", m)
	}
}

func TestLandscapeTableUsesAvailableCellSpace(t *testing.T) {
	src := "|" + strings.Repeat(" 计量 |", 19) + "\n|" + strings.Repeat("---:|", 19) + "\n|" + strings.Repeat(" 12 |", 19) + "\n"
	var proof Proof
	_, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Paper: "A5", Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{1: {LandscapeTable: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	table := proof.Tables[1]
	if !table.FitsLandscape() {
		t.Fatal("unnecessary single character wrapping", table)
	}
	count := 0
	for _, page := range proof.Pages {
		for _, op := range page {
			if op.Block == 1 && op.Text != "" {
				if op.Text != "12" && op.Text != "计量" {
					t.Fatal("unexpected split", op.Text)
				}
				if op.Size < 10 {
					t.Fatal("table font shrunk", op.Size)
				}
				count++
			}
		}
	}
	if count != 38 {
		t.Fatal("missing table cells", count)
	}
}

func TestDiagramFitXYMaintainsTicksOnA5(t *testing.T) {
	for _, dir := range []string{"", " horizontal"} {
		src := "## Sales\n\n~~~mermaid\nxychart-beta" + dir + "\ntitle Sales\nx-axis \"Quarter\" [Q1,Q2,Q3]\ny-axis \"Income\" 0 --> 40\nbar [10,20,30]\nline [30,10,20]\n~~~\n"
		var proof Proof
		data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Paper: "A5", Proof: &proof, Repairs: Repairs{Blocks: map[int]BlockRepair{2: {CompactDiagram: true}}}})
		if err != nil {
			t.Fatal(err)
		}
		if len(proof.Diagrams) != 1 || proof.Diagrams[0].Pt < 8 {
			t.Errorf("small ticks on %q %+v", dir, proof.Diagrams)
		}
		text := pdfText(t, data)
		for _, value := range []string{"Quarter", "Income", "10", "20", "30", "40", "Q1", "Q2", "Q3"} {
			if !strings.Contains(text, value) {
				t.Error("lost tick", value)
			}
		}
	}
}
func TestDiagramLabelsPreserveMathAndShape(t *testing.T) {
	src := "# Weekly 🚀\n\n~~~mermaid\nflowchart LR\nA[𝑥] --> B[🚀]\n~~~\n"
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(src), nil, testFont(t), Options{Proof: &proof, Repairs: Repairs{CodepointLabels: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(proof.Diagrams) != 1 {
		t.Fatal("missing diagram")
	}
	text := pdfText(t, data)
	if strings.Contains(text, "[U+1D465]") || !strings.Contains(text, "x") || strings.Count(text, "[U+1F680]") != 2 {
		t.Fatalf("changed math or interpreted bracket as diagram syntax: %q", text)
	}
}
