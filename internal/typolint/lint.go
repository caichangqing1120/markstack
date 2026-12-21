package typolint

import (
	"strings"

	"markstack/internal/markdownsyntax"
)

func LintProse(src string) markdownsyntax.TypographyReport {
	return LintProseWithOptions(src, markdownsyntax.TypographyLintOptions{PanguSpacing: true})
}

func LintProseWithOptions(src string, opts markdownsyntax.TypographyLintOptions) markdownsyntax.TypographyReport {
	var runs []WritingRun
	ForEachWritingRun(src, func(run WritingRun) {
		runs = append(runs, run)
	})
	runTexts := make([]string, len(runs))
	for i, run := range runs {
		runTexts[i] = src[run.Start:run.End]
	}

	// Normalize balanced quotation marks across prose runs within each paragraph so
	// quotes spanning inline formatting (e.g. “使用 **Go** 语言”) stay paired while
	// protected spans (code/math/URLs/HTML) are never touched.
	quoteIssuesByRun := make([]bool, len(runs))
	if opts.QuoteStyle == "corner" || opts.QuoteStyle == "curly" {
		runIdx := 0
		for _, group := range GroupRunsByParagraph(src, runs) {
			n := len(group)
			slice := runTexts[runIdx : runIdx+n]
			if updated, changed := markdownsyntax.NormalizePairedQuotesAcrossRuns(slice, opts.QuoteStyle); changed {
				for j := 0; j < n; j++ {
					if updated[j] != slice[j] {
						runTexts[runIdx+j] = updated[j]
						quoteIssuesByRun[runIdx+j] = true
					}
				}
			}
			runIdx += n
		}
	}

	runOpts := opts
	runOpts.QuoteStyle = ""

	var out strings.Builder
	var report markdownsyntax.TypographyReport
	last, line := 0, 1
	space := func() {
		out.WriteByte(' ')
		report.Issues = append(report.Issues, markdownsyntax.TypographyIssue{Line: line, Kind: "pangu_spacing", Summary: "中英文/数字之间补充盘古间距"})
	}
	for i, run := range runs {
		start, end := run.Start, run.End
		if start < last {
			continue
		}
		line += strings.Count(src[last:start], "\n")
		out.WriteString(src[last:start])
		if opts.PanguSpacing && run.SpaceBefore {
			space()
		}
		if quoteIssuesByRun[i] {
			report.Issues = append(report.Issues, markdownsyntax.TypographyIssue{Line: line, Kind: "quote_style", Summary: "成对引号风格统一"})
		}
		for part := range strings.SplitAfterSeq(runTexts[i], "\n") {
			body := strings.TrimSuffix(strings.TrimSuffix(part, "\n"), "\r")
			fixed := markdownsyntax.LintTypographyWithOptions(body, runOpts)
			for _, issue := range fixed.Issues {
				issue.Line = line
				report.Issues = append(report.Issues, issue)
			}
			out.WriteString(fixed.FixedText)
			out.WriteString(part[len(body):])
			if strings.HasSuffix(part, "\n") {
				line++
			}
		}
		if opts.PanguSpacing && run.SpaceAfter {
			space()
		}
		last = end
	}
	out.WriteString(src[last:])
	report.FixedText = out.String()
	report.Changed = report.FixedText != src
	return report
}

func GroupRunsByParagraph(source string, runs []WritingRun) [][]WritingRun {
	if len(runs) == 0 {
		return nil
	}
	var groups [][]WritingRun
	cur := []WritingRun{runs[0]}
	for i := 1; i < len(runs); i++ {
		gap := source[runs[i-1].End:runs[i].Start]
		if strings.Contains(gap, "\n\n") || strings.Contains(gap, "\r\n\r\n") {
			groups = append(groups, cur)
			cur = []WritingRun{runs[i]}
			continue
		}
		cur = append(cur, runs[i])
	}
	groups = append(groups, cur)
	return groups
}
