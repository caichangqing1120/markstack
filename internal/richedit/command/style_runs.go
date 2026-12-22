package command

import (
	"sort"

	"markstack/internal/richedit"
)

// htmlStyleRun uses block-visible bytes; markup never enters the input editor.
type StyleRun struct {
	Start, End int
	Leaf       richedit.Leaf
}

func StyleRuns(block richedit.Block, value string) []StyleRun {
	var original []StyleRun
	at := 0
	for _, leaf := range block.Leaves {
		original = append(original, StyleRun{at, at + len(leaf.Visible), leaf})
		at += len(leaf.Visible)
	}
	diff := Diff([]byte(block.Visible), []byte(value))
	if len(diff) == 0 {
		return original
	}
	p := diff[0]
	delta := len(p.Text) - (p.End - p.Start)
	owner := -1
	for i, r := range original {
		if r.Leaf.ImageSource == "" && r.Start <= p.Start && (p.Start < r.End || p.Start == p.End && p.Start == r.End) {
			owner = i
			break
		}
	}
	if owner < 0 && len(original) > 0 {
		owner = len(original) - 1
	}
	var runs []StyleRun
	for i, r := range original {
		if r.Start < p.Start {
			end := min(r.End, p.Start)
			if end > r.Start {
				runs = append(runs, StyleRun{r.Start, end, r.Leaf})
			}
		}
		if i == owner && len(p.Text) > 0 {
			runs = append(runs, StyleRun{p.Start, p.Start + len(p.Text), r.Leaf})
		}
		if r.End > p.End {
			start := max(r.Start, p.End)
			if r.End > start {
				runs = append(runs, StyleRun{start + delta, r.End + delta, r.Leaf})
			}
		}
		if r.Leaf.ImageSource != "" && r.Start == r.End {
			pos := r.Start
			if pos > p.End {
				pos += delta
			}
			runs = append(runs, StyleRun{pos, pos, r.Leaf})
		}
	}
	if len(runs) == 0 {
		runs = append(runs, StyleRun{0, len(value), richedit.Leaf{}})
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].Start < runs[j].Start })
	return runs
}
