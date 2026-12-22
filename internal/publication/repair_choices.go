package publication

import (
	"strings"
	"unicode/utf8"

	"markstack/internal/exportpdf"
)

// Only verified sheets can be navigated. A truncated continuation is never
// offered as the last sheet of a successful repair.
func RepairRange(r *Result, issue Issue) (int, int) {
	var first, last int
	switch issue.Kind {
	case "diagram-text":
		item := r.Diagrams[issue.Block]
		first, last = item.First, item.Last
	case "wide-table":
		item := r.Proof.Tables[issue.Block]
		first, last = item.FirstPage, item.LastPage
	}
	if first > 0 && last >= first && last <= len(r.Proof.Pages) {
		return first - 1, last - 1
	}
	page := RepairPage(r, issue)
	return page, page
}

// A change represents a single decision. Several long lines in one listing
// share the same wrap setting. Text fixes are always individual source ranges.
type RepairChange struct {
	Issue       Issue
	Title       string
	Count       int
	Mode        string
	Orientation exportpdf.DiagramOrientation
	Selected    bool
	Added       bool // A new pagination finding surfaced by the current selection.
}

// RepairChoices groups repeated layout findings by block and keeps each
// editable source range separate. Unsupported and generated findings are
// intentionally omitted.
func (out *Result) RepairChoices(source string, canEdit bool, unresolved map[int]bool) []RepairChange {
	var changes []RepairChange
	type group struct {
		kind  string
		block int
	}
	grouped := make(map[group]int)
	for _, issue := range out.Issues {
		if issue.Generated {
			continue
		}
		var mode string
		key := group{issue.Kind, issue.Block}
		var tag string
		if issue.Block > 0 && issue.Block <= len(out.Proof.BlockTags) {
			tag = out.Proof.BlockTags[issue.Block-1]
		}
		switch issue.Kind {
		case "diagram-text":
			mode = out.Diagrams[issue.Block].Mode
			if mode == "" || issue.Start < 0 || unresolved[issue.Block] {
				continue
			}
		case "wide-table":
			if tag != "table" || !out.Proof.Tables[issue.Block].Previewed || unresolved[issue.Block] {
				continue
			}
			mode = "wide-table"
		case "punctuation":
			if !canEdit || !repairablePunctuation(source, issue) {
				continue
			}
			mode = "dedupe"
			key.block = issue.Start
		case "wide-code":
			if tag != "pre" || issue.Page == 0 {
				continue
			}
			mode = "wrap88"
		case "orphan-heading", "orphan-line":
			// A landscape table already moves to a new sheet with its header.
			if _, planned := grouped[group{"wide-table", issue.Block}]; planned {
				continue
			}
			if unresolved[issue.Block] {
				continue
			}
			mode = paginationMode(tag)
		case "glyph":
			block := out.Proof.KeyLabelBlocks[rune(issue.Number)]
			if block == 0 {
				continue
			}
			if issue.Block != block {
				issue.Block, issue.Line = block, 0
				issue.Page = RepairPage(out, issue) + 1
			}
			key.block = issue.Number
			mode = "label"
		default:
			continue
		}
		if i, ok := grouped[key]; ok {
			changes[i].Count += max(1, issue.CodeLines)
			continue
		}
		grouped[key] = len(changes)
		changes = append(changes, RepairChange{Issue: issue, Count: max(1, issue.CodeLines), Mode: mode, Selected: true})
	}
	return changes
}

func paginationMode(tag string) string {
	if tag == "p" {
		return "balance"
	}
	return "next"
}

func repairablePunctuation(source string, issue Issue) bool {
	return issue.Kind == "punctuation" && !issue.Generated && issue.Start >= 0 && issue.End > issue.Start && issue.End <= len(source) && utf8.RuneCountInString(issue.Replacement) == 1 && strings.Contains("，。、！？：；", issue.Replacement) && source[issue.Start:issue.End] == issue.Replacement+issue.Replacement
}

// Offer new page breaks as independent, unchecked decisions. Do not resurrect
// findings from previous rounds or from the next batch of a capped list.
func (after *Result) MergeFindings(before *Result, changes []RepairChange, active int) ([]RepairChange, int) {
	known := make(map[int]bool)
	keep := changes[:0]
	for i, change := range changes {
		if change.Added && !change.Selected && !after.Stranded[change.Issue.Block] {
			if i < active {
				active--
			}
			continue
		}
		if change.pagination() || change.Issue.Kind == "wide-table" {
			known[change.Issue.Block] = true
		}
		keep = append(keep, change)
	}
	changes = keep
	active = min(active, len(keep)-1)
	for _, issue := range after.Issues {
		if len(changes) >= MaxIssues {
			break
		}
		id := issue.Block
		if issue.Generated || id < 1 || id > len(after.Proof.BlockTags) || before.Stranded[id] || known[id] {
			continue
		}
		change := RepairChange{Issue: issue, Count: 1, Added: true}
		if !change.pagination() {
			continue
		}
		change.Mode = paginationMode(after.Proof.BlockTags[id-1])
		change.Title = after.headingTitle(issue)
		changes = append(changes, change)
		known[id] = true
	}
	return changes, active
}

// The same paragraph can land on a different sheet after reflow. Follow its
// proof ID rather than comparing unrelated text at the old page number.
func RepairPage(result *Result, issue Issue) int {
	pages := result.Proof.Pages
	if len(pages) == 0 {
		return -1
	}
	target := min(len(pages)-1, max(0, issue.Page-1))
	if issue.Block <= 0 {
		return target
	}
	for dist := 0; dist < len(pages); dist++ {
		for _, i := range []int{target + dist, target - dist} {
			if i < 0 || i >= len(pages) {
				continue
			}
			for _, op := range pages[i] {
				if !op.Running && op.Block == issue.Block && (op.Text != "" || op.Image != "" || op.Scene != nil) {
					return i
				}
			}
		}
	}
	return -1
}
