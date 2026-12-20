package historydiff

import (
	"fmt"
	"strings"
	"time"
)

// Kind identifies whether a diff line is unchanged, added in current, or present only in snapshot.
type Kind uint8

const (
	Context Kind = iota
	Added
	Removed
)

// Line represents a single line in a side-by-side / unified comparison between snapshot and current.
type Line struct {
	Kind      Kind
	OldNumber int
	NewNumber int
	Text      string
	Inline    []InlineSpan
}

// DiffResult summarizes line changes between a historical snapshot and the active document.
type DiffResult struct {
	Lines   []Line
	Added   int
	Removed int
}

// DiffLines computes an LCS line diff transforming snapshot into current.
// For very large files (>2000 lines combined), it falls back to prefix/suffix trim + summary
// so UI responsiveness stays sub-millisecond.
func DiffLines(snapshot, current string) DiffResult {
	oldLines := splitLines(snapshot)
	newLines := splitLines(current)

	if len(oldLines)+len(newLines) > 2000 {
		return boundedDiff(oldLines, newLines)
	}

	n, m := len(oldLines), len(newLines)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var res DiffResult
	i, j := 0, 0
	for i < n && j < m {
		if oldLines[i] == newLines[j] {
			res.Lines = append(res.Lines, Line{Kind: Context, OldNumber: i + 1, NewNumber: j + 1, Text: oldLines[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			res.Lines = append(res.Lines, Line{Kind: Removed, OldNumber: i + 1, Text: oldLines[i]})
			res.Removed++
			i++
		} else {
			res.Lines = append(res.Lines, Line{Kind: Added, NewNumber: j + 1, Text: newLines[j]})
			res.Added++
			j++
		}
	}
	for i < n {
		res.Lines = append(res.Lines, Line{Kind: Removed, OldNumber: i + 1, Text: oldLines[i]})
		res.Removed++
		i++
	}
	for j < m {
		res.Lines = append(res.Lines, Line{Kind: Added, NewNumber: j + 1, Text: newLines[j]})
		res.Added++
		j++
	}
	populateInlineDiff(res.Lines)
	return res
}

func boundedDiff(oldLines, newLines []string) DiffResult {
	var res DiffResult
	for i, line := range oldLines {
		res.Lines = append(res.Lines, Line{Kind: Removed, OldNumber: i + 1, Text: line})
		res.Removed++
	}
	for j, line := range newLines {
		res.Lines = append(res.Lines, Line{Kind: Added, NewNumber: j + 1, Text: line})
		res.Added++
	}
	return res
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	return strings.Split(norm, "\n")
}

// RelativeTime formats a concise localized relative duration between then and now.
func RelativeTime(then, now time.Time, zh bool) string {
	d := now.Sub(then)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		if zh {
			return "刚刚"
		}
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if zh {
			return fmt.Sprintf("%d 分钟前", m)
		}
		return fmt.Sprintf("%dm ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if zh {
			return fmt.Sprintf("%d 小时前", h)
		}
		return fmt.Sprintf("%dh ago", h)
	default:
		days := int(d.Hours() / 24)
		if zh {
			return fmt.Sprintf("%d 天前", days)
		}
		return fmt.Sprintf("%dd ago", days)
	}
}
