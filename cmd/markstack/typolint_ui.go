package main

import (
	"fmt"
	"strings"
	"time"

	"markstack/internal/editproposal"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func currentCommittedHash(doc *session.Document) string {
	if doc == nil {
		return ""
	}
	return editproposal.ComputeHash(doc.Editor.CommittedString())
}

func (state *model) runLocalTypographyLint() {
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() {
		msg := state.local("当前文档不支持中英排版精修检查", "Current document does not support typography lint")
		state.message = msg
		return
	}
	if state.documentComposing(cur) {
		msg := state.local("请先完成输入法组合再执行排版精修", "Finish IME composition before running typography lint")
		state.message = msg
		return
	}
	if !state.flushCardDraft() {
		return
	}
	state.syncDocumentGenerations()
	committed := cur.Editor.CommittedString()
	terms, dictErr := writingDictionary(state, false)
	if dictErr != nil {
		state.message = dictErr.Error()
		state.showToast(dictErr.Error(), dictErr.Error())
		return
	}
	report := lintWritingProseWithOptions(committed, markdownsyntax.TypographyLintOptions{
		PanguSpacing: state.preferences.TypographyPanguSpace,
		QuoteStyle:   state.preferences.TypographyQuoteStyle,
		Terms:        writingTermsToTypography(terms),
	})
	if !report.Changed || len(report.Issues) == 0 {
		msg := state.local("排版检查通过：中英文间距与标点干净规范", "Typography check passed: spacing & punctuation are clean")
		state.message = msg
		state.showToast(msg, msg)
		return
	}

	propID := fmt.Sprintf("typolint-%d-%d", cur.ID, time.Now().UnixNano())
	proposal := editproposal.Proposal{
		ID:           propID,
		Source:       editproposal.SourceAI,
		DocumentID:   cur.ID,
		Generation:   state.documentGeneration(cur),
		Path:         cur.Path,
		BaseHash:     editproposal.ComputeHash(committed),
		Start:        0,
		End:          len(committed),
		OriginalText: committed,
		ProposedText: report.FixedText,
		Mode:         editproposal.ModeReplace,
		Summary:      fmt.Sprintf(state.local("中英排版精修（检出 %d 处间距/标点/叠词优化）", "CJK/Latin Typography Polish (%d refinements)"), len(report.Issues)),
		Status:       editproposal.StatusPending,
		CreatedAt:    time.Now(),
	}
	if err := state.aiCtrl().enqueueEditProposal(proposal, nil); err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	if rev := state.proposals.reviews[propID]; rev != nil {
		rev.providerLabel = state.local("本地排版精修", "Local Typography Lint")
	}
	msg := fmt.Sprintf(state.local("已生成 %d 处中英排版精修建议，请在审阅卡中确认或按块采纳", "Generated %d typography refinements — review in proposal card"), len(report.Issues))
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
}

func lintWritingProse(src string) markdownsyntax.TypographyReport {
	return lintWritingProseWithOptions(src, markdownsyntax.TypographyLintOptions{PanguSpacing: true})
}

func lintWritingProseWithOptions(src string, opts markdownsyntax.TypographyLintOptions) markdownsyntax.TypographyReport {
	var runs []writingRun
	forEachWritingRun(src, func(run writingRun) {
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
		for _, group := range groupWritingRunsByParagraph(src, runs) {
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
		if opts.PanguSpacing && run.spaceBefore {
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
		if opts.PanguSpacing && run.spaceAfter {
			space()
		}
		last = end
	}
	out.WriteString(src[last:])
	report.FixedText = out.String()
	report.Changed = report.FixedText != src
	return report
}
