package main

import (
	"fmt"
	"strings"

	"markstack/internal/publication"
)

const minimumDiagramPt = 8.0

type diagramMeasurement struct {
	pt          float64
	compactable bool
}

// Use the point size emitted by the PDF renderer, including both page margins
// and the space taken up by the heading. Math and raster images have no value.
func (out *publicationResult) diagramFindings(source string) {
	line, offset := 1, 0
	for i, page := range out.proof.Pages {
		for _, item := range page {
			if item.Running || item.Block < 1 || item.DiagramPt <= 0 {
				continue
			}
			id := item.Block
			if out.diagrams == nil {
				out.diagrams = make(map[int]diagramMeasurement)
			}
			standalone := id <= len(out.proof.BlockTags) && out.proof.BlockTags[id-1] == "markstack-vector"
			if recorded, ok := out.diagrams[id]; !ok || recorded.pt > item.DiagramPt {
				out.diagrams[id] = diagramMeasurement{pt: item.DiagramPt, compactable: standalone && item.Flowchart}
			}
			if item.DiagramPt >= minimumDiagramPt {
				continue
			}
			if len(out.issues) >= publication.MaxIssues {
				out.omittedPageIssues++
				continue
			}
			issue := publication.Issue{Kind: "diagram-text", Severity: publication.Warning, Page: i + 1, Block: id, Start: -1, End: -1, DiagramPt: item.DiagramPt, ZH: "图表文字偏小", EN: "Small diagram text"}
			if id <= len(out.starts) {
				at := out.starts[id-1]
				if at >= 0 && at < len(source) {
					if at < offset {
						line, offset = 1, 0
					}
					line += strings.Count(source[offset:at], "\n")
					offset = at
					issue.Line, issue.Start, issue.End = line, at, at
				}
			}
			out.issues = append(out.issues, issue)
		}
	}
}

func diagramPoints(pt float64) string {
	// Rounding a warning up to the threshold would make it look like a pass.
	if pt < minimumDiagramPt {
		pt = min(pt, minimumDiagramPt-0.01)
	}
	return fmt.Sprintf("%.2f pt", pt)
}
