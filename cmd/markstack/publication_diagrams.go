package main

import (
	"fmt"
	"strings"

	"markstack/internal/exportpdf"
	"markstack/internal/publication"
)

const minimumDiagramPt = exportpdf.MinimumDiagramPt

type diagramMeasurement struct {
	pt          float64
	mode        string
	first, last int
	landscape   bool
}

// Use the point size emitted by the PDF renderer, including both page margins
// and the space taken up by the heading. Math and raster images have no value.
func (out *publicationResult) diagramFindings(source string) {
	line, offset := 1, 0
	for _, item := range out.proof.Diagrams {
		id := item.Block
		if item.Previewed {
			if out.diagrams == nil {
				out.diagrams = make(map[int]diagramMeasurement)
			}
			measurement := diagramMeasurement{pt: item.Pt, first: item.FirstPage, last: item.LastPage, landscape: item.Landscape}
			if id > 0 && id <= len(out.proof.BlockTags) && out.proof.BlockTags[id-1] == "markstack-vector" {
				switch {
				case item.Sequence:
					measurement.mode = "sequence-pages"
				case item.Flowchart:
					measurement.mode = "compact-flow"
				default:
					measurement.mode = "fit-diagram"
				}
			}
			out.diagrams[id] = measurement
		}
		if item.Pt >= minimumDiagramPt {
			continue
		}
		if len(out.issues) >= publication.MaxIssues {
			out.omittedPageIssues++
			continue
		}
		issue := publication.Issue{Kind: "diagram-text", Severity: publication.Warning, Page: item.Page, Block: id, Start: -1, End: -1, DiagramPt: item.Pt, ZH: "图表文字偏小", EN: "Small diagram text"}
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

func diagramPoints(pt float64) string {
	// Rounding a warning up to the threshold would make it look like a pass.
	if pt < minimumDiagramPt {
		pt = min(pt, minimumDiagramPt-0.01)
	}
	return fmt.Sprintf("%.2f pt", pt)
}
