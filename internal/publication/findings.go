package publication

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"

	"markstack/internal/bundledfont"
	"markstack/internal/exportpdf"
	"markstack/internal/workspace"
)

const MinimumDiagramPt = exportpdf.MinimumDiagramPt

type DiagramMeasurement struct {
	Pt        float64
	Mode      string
	First     int
	Last      int
	Landscape bool
}

// ProofFindings accumulates pagination, diagram and glyph issues over a proof.
type ProofFindings struct {
	Stranded          map[int]bool // All stranded blocks, including those beyond the issue limit.
	VerifiedThrough   int          // Last complete block before a truncated page.
	Embeds, Citations workspace.ExpansionMap
	Issues            []Issue
	Proof             exportpdf.Proof
	Starts            []int
	Diagrams          map[int]DiagramMeasurement
	OmittedPageIssues int
}

func (f *ProofFindings) GlyphFindings(ctx context.Context, source string, primary, serif []byte, extraBold ...[]byte) {
	var bold []byte
	if len(extraBold) > 0 {
		bold = extraBold[0]
	} else if sysBold, ok := exportpdf.SystemBoldFont(); ok {
		bold = sysBold
	}
	type glyphBucket struct {
		data  []byte
		match func(exportpdf.ProofItem) bool
	}
	buckets := []glyphBucket{
		{
			data:  primary,
			match: func(op exportpdf.ProofItem) bool { return !op.Serif && !op.Mono && !op.TrueBold },
		},
		{
			data:  serif,
			match: func(op exportpdf.ProofItem) bool { return op.Serif && !op.Mono && !op.TrueBold },
		},
		{
			data:  bundledfont.MonoRegular(),
			match: func(op exportpdf.ProofItem) bool { return op.Mono },
		},
		{
			data:  bold,
			match: func(op exportpdf.ProofItem) bool { return op.TrueBold },
		},
	}
	var buf sfnt.Buffer
	for _, bucket := range buckets {
		if len(bucket.data) == 0 || len(f.Issues) >= MaxIssues {
			continue
		}
		face, err := sfnt.Parse(bucket.data)
		if err != nil {
			continue
		}
		checked := make(map[rune]bool)
		for pageIndex, page := range f.Proof.Pages {
			for _, op := range page {
				if ctx.Err() != nil || len(f.Issues) >= MaxIssues {
					return
				}
				if op.Running || !bucket.match(op) || op.Text == "" {
					continue
				}
				for _, r := range op.Text {
					if checked[r] || unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
						continue
					}
					checked[r] = true
					if index, err := face.GlyphIndex(&buf, r); err != nil || index != 0 {
						continue
					}
					issue := Issue{Kind: "glyph", Start: -1, Severity: Warning, Number: int(r), ZH: "PDF 字体缺少字符 U+%04X", EN: "PDF font lacks character U+%04X"}
					issue.Page, issue.Block = pageIndex+1, op.Block
					if op.Block > 0 && op.Block <= len(f.Starts) {
						start := f.Starts[op.Block-1]
						end := len(source)
						for _, boundary := range f.Starts[op.Block:] {
							if boundary > start {
								end = boundary
								break
							}
						}
						if start >= 0 && start < end && end <= len(source) {
							if at := strings.IndexRune(source[start:end], r); at >= 0 {
								issue.Start = start + at
								issue.End = issue.Start + utf8.RuneLen(r)
								issue.Line = 1 + strings.Count(source[:issue.Start], "\n")
							}
						}
					}
					f.Issues = append(f.Issues, issue)
					if len(f.Issues) >= MaxIssues {
						return
					}
				}
			}
		}
	}
}

// Use the point size emitted by the PDF renderer, including both page margins
// and the space taken up by the heading. Math and raster images have no value.
func (f *ProofFindings) DiagramFindings(source string) {
	line, offset := 1, 0
	for _, item := range f.Proof.Diagrams {
		id := item.Block
		if item.Previewed {
			if f.Diagrams == nil {
				f.Diagrams = make(map[int]DiagramMeasurement)
			}
			measurement := DiagramMeasurement{Pt: item.Pt, First: item.FirstPage, Last: item.LastPage, Landscape: item.Landscape}
			if id > 0 && id <= len(f.Proof.BlockTags) && f.Proof.BlockTags[id-1] == "markstack-vector" {
				switch {
				case item.Sequence:
					measurement.Mode = "sequence-pages"
				case item.Flowchart:
					measurement.Mode = "compact-flow"
				default:
					measurement.Mode = "fit-diagram"
				}
			}
			f.Diagrams[id] = measurement
		}
		if item.Pt >= MinimumDiagramPt {
			continue
		}
		if len(f.Issues) >= MaxIssues {
			f.OmittedPageIssues++
			continue
		}
		issue := Issue{Kind: "diagram-text", Severity: Warning, Page: item.Page, Block: id, Start: -1, End: -1, DiagramPt: item.Pt, ZH: "图表文字偏小", EN: "Small diagram text"}
		if id <= len(f.Starts) {
			at := f.Starts[id-1]
			if at >= 0 && at < len(source) {
				if at < offset {
					line, offset = 1, 0
				}
				line += strings.Count(source[offset:at], "\n")
				offset = at
				issue.Line, issue.Start, issue.End = line, at, at
			}
		}
		f.Issues = append(f.Issues, issue)
	}
}

func DiagramPoints(pt float64) string {
	// Rounding a warning up to the threshold would make it look like a pass.
	if pt < MinimumDiagramPt {
		pt = min(pt, MinimumDiagramPt-0.01)
	}
	return fmt.Sprintf("%.2f pt", pt)
}
