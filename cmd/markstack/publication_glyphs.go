package main

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
	"markstack/internal/publication"
)

// Only inspect text actually sent to PDF, using the face selected by the
// renderer. Looking at the raw Markdown would flag hidden URLs and metadata.
func (out *publicationResult) glyphFindings(ctx context.Context, source string, primary, serif []byte) {
	var buf sfnt.Buffer
	for _, useSerif := range []bool{false, true} {
		data := primary
		if useSerif {
			data = serif
		}
		if len(data) == 0 || len(out.issues) >= publication.MaxIssues {
			continue
		}
		face, err := sfnt.Parse(data)
		if err != nil {
			continue
		}
		checked := make(map[rune]bool)
		for pageIndex, page := range out.proof.Pages {
			for _, op := range page {
				if ctx.Err() != nil || len(out.issues) >= publication.MaxIssues {
					return
				}
				if op.Running || op.Serif != useSerif || op.Text == "" {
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
					issue := publication.Issue{Kind: "glyph", Start: -1, Severity: publication.Warning, Number: int(r), ZH: "PDF 字体缺少字符 U+%04X", EN: "PDF font lacks character U+%04X"}
					issue.Page, issue.Block = pageIndex+1, op.Block
					if op.Block > 0 && op.Block <= len(out.starts) {
						start := out.starts[op.Block-1]
						end := len(source)
						for _, boundary := range out.starts[op.Block:] {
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
					out.issues = append(out.issues, issue)
					if len(out.issues) >= publication.MaxIssues {
						return
					}
				}
			}
		}
	}
}
