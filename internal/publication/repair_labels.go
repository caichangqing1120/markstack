package publication

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/exportpdf"
	"markstack/internal/i18n"
)

type proofTitle struct {
	strings.Builder
	baseline float64
}

func (title *proofTitle) add(op exportpdf.ProofItem) {
	if op.Text == "" {
		return
	}
	if title.Len() > 0 && op.Y != title.baseline {
		last, _ := utf8.DecodeLastRuneInString(title.String())
		next, _ := utf8.DecodeRuneInString(op.Text)
		if unicode.Is(unicode.Latin, last) && unicode.Is(unicode.Latin, next) {
			title.WriteByte(' ')
		}
	}
	title.WriteString(op.Text)
	title.baseline = op.Y
}

// NameChanges uses the preceding heading to distinguish similar diagrams in the local list.
// Scan the proof once even when hundreds of diagrams need attention.
func (out *Result) NameChanges(changes []RepairChange) {
	targets := make(map[int]*RepairChange)
	for i, change := range changes {
		switch change.Issue.Kind {
		case "diagram-text", "wide-table":
			targets[change.Issue.Block] = &changes[i]
		case "orphan-heading":
			changes[i].Title = out.headingTitle(change.Issue)
		}
	}
	var heading int
	var title proofTitle
	for _, page := range out.Proof.Pages {
		if len(targets) == 0 {
			break
		}
		for _, op := range page {
			if op.Running || op.Block <= 0 {
				continue
			}
			if op.Heading {
				if op.Block != heading {
					heading = op.Block
					title.Reset()
				}
				title.add(op)
			} else if target := targets[op.Block]; target != nil {
				target.Title = strings.TrimSpace(title.String())
				delete(targets, op.Block)
			}
		}
	}
}

// Heading text is only needed for the local review, never in the provider payload.
func (out *Result) headingTitle(issue Issue) string {
	if issue.Kind != "orphan-heading" || issue.Page < 1 || issue.Page > len(out.Proof.Pages) {
		return ""
	}
	var title proofTitle
	for _, op := range out.Proof.Pages[issue.Page-1] {
		if op.Heading && op.Block == issue.Block {
			title.add(op)
		}
	}
	return strings.TrimSpace(title.String())
}

func (change RepairChange) Name(locale i18n.Locale) string {
	if change.Title == "" {
		if change.Mode == "sequence-pages" {
			return i18n.Legacy(locale, "时序图文字偏小", "Small sequence labels")
		}
		return change.Issue.Title(locale)
	}
	var kind string
	switch change.Mode {
	case "sequence-pages":
		kind = i18n.Legacy(locale, "时序图", "Sequence")
	case "compact-flow":
		kind = i18n.Legacy(locale, "流程图", "Flowchart")
	case "fit-diagram":
		kind = i18n.Legacy(locale, "图表", "Diagram")
	case "wide-table":
		kind = i18n.Legacy(locale, "表格", "Table")
	}
	if kind == "" || strings.HasPrefix(change.Title, kind) {
		return change.Title
	}
	return kind + " · " + change.Title
}

func (change RepairChange) Description(locale i18n.Locale) string {
	switch change.Mode {
	case "sequence-pages":
		return i18n.Legacy(locale, "按消息分段，续页重复参与者", "Split at messages and repeat participants")
	case "fit-diagram":
		return i18n.Legacy(locale, "按可用空间放大图表", "Enlarge to fit the page")
	case "wide-table":
		return i18n.Legacy(locale, "单独使用横向页", "Use landscape for this block")
	case "compact-flow":
		return i18n.Legacy(locale, "在 PDF 中纵向紧凑排版", "Compact vertical layout in PDF")
	case "wrap72", "wrap88", "wrap96":
		return fmt.Sprintf(i18n.Legacy(locale, "仅显示折行，最多 %s 字符", "Soft wrap at %s characters"), strings.TrimPrefix(change.Mode, "wrap"))
	case "next":
		if change.Issue.Kind == "orphan-heading" {
			return i18n.Legacy(locale, "标题随正文移到下一页", "Move heading with its text")
		}
		return i18n.Legacy(locale, "整块移到下一页", "Start block on next page")
	case "balance":
		return i18n.Legacy(locale, "平衡分页处的行数", "Balance lines at page breaks")
	case "dedupe":
		return change.Issue.Replacement + change.Issue.Replacement + "  →  " + change.Issue.Replacement + "  ·  " + i18n.Legacy(locale, "修改原文", "Source edit")
	case "label":
		return fmt.Sprintf("%c  →  %s", change.Issue.Number, exportpdf.KeyLabel(rune(change.Issue.Number)))
	}
	return ""
}
