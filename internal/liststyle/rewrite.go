package liststyle

import (
	"strconv"
	"strings"

	"markstack/internal/markdownedit"
)

// Rewrite changes only markers and the leading spaces bound to their widths.
// Verify the resulting tree before returning any changes to the editor.
func (idx Index) Rewrite(source string, group int, ordered bool, start int) ([]markdownedit.SourcePatch, error) {
	refuse := markdownedit.ErrReadOnlyBlock
	if group < 0 || group >= len(idx.Groups) || start < 0 || start > 999999999 {
		return nil, refuse
	}
	g := idx.Groups[group]
	if g.Task {
		return nil, refuse
	}
	convert := g.Ordered != ordered
	delimiter := ""
	if convert {
		delimiter = idx.freeDelimiter(source, group, ordered)
		if delimiter == "" {
			return nil, refuse
		}
	}
	var out []markdownedit.SourcePatch
	shifts := make([]int, g.Limit-g.First)
	ordinal := start
	counts := map[int]int{}
	for i := g.First; i < g.Limit; i++ {
		v := idx.Items[i]
		if v.HasOtherBlocks || v.Task || v.Group != group || v.Content > len(source) || v.End > len(source) || v.Start < v.Line || v.Start >= v.Content {
			return nil, refuse
		}
		before := source[v.Line:v.Content]
		if strings.ContainsAny(before, "\t\r\n") {
			return nil, refuse
		}
		prefix := source[v.Start:v.Content]
		token := strings.TrimRight(prefix, " ")
		if token == "" {
			return nil, refuse
		}
		shift := 0
		if v.Parent >= 0 {
			shift = shifts[v.Parent-g.First]
		}
		indent := v.Start - v.Line + shift
		if indent < 0 {
			return nil, refuse
		}
		replacement := token
		if convert {
			replacement = delimiter
			if ordered {
				counts[v.Parent]++
				replacement = strconv.Itoa(counts[v.Parent]) + delimiter
			}
		} else if ordered && v.Parent < 0 {
			if ordinal > 999999999 || !v.Ordered {
				return nil, refuse
			}
			replacement = strconv.Itoa(ordinal) + token[len(token)-1:]
			ordinal++
		}
		shifts[i-g.First] = shift + len(replacement) - len(token)
		changed := strings.Repeat(" ", indent) + replacement
		end := v.Start + len(token)
		if source[v.Line:end] != changed {
			out = append(out, markdownedit.SourcePatch{Start: v.Line, End: end, Text: changed})
		}
		// A continuation line belongs to the same item but has no marker.
		delta := shifts[i-g.First]
		if delta != 0 {
			for offset := v.Content; offset < v.End; {
				p := strings.IndexByte(source[offset:v.End], '\n')
				if p < 0 {
					break
				}
				offset += p + 1
				if offset >= v.End {
					break
				}
				count := 0
				for offset+count < v.End && source[offset+count] == ' ' {
					count++
				}
				if count < v.Content-v.Line || count+delta < 0 {
					return nil, refuse
				}
				out = append(out, markdownedit.SourcePatch{Start: offset, End: offset + count, Text: strings.Repeat(" ", count+delta)})
			}
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	var next strings.Builder
	from := 0
	for _, p := range out {
		if p.Start < from || p.End > len(source) {
			return nil, refuse
		}
		next.WriteString(source[from:p.Start])
		next.WriteString(p.Text)
		from = p.End
	}
	next.WriteString(source[from:])
	after := Build(next.String(), markdownedit.Parse([]byte(next.String())))
	if len(idx.Items) != len(after.Items) || len(idx.Groups) != len(after.Groups) {
		return nil, refuse
	}
	for i, v := range idx.Items {
		x := after.Items[i]
		want := v.Ordered
		if convert && v.Group == group {
			want = ordered
		}
		if x.Parent != v.Parent || x.Group != v.Group || x.Ordered != want || x.Task != v.Task || x.HasOtherBlocks != v.HasOtherBlocks {
			return nil, refuse
		}
	}
	return out, nil
}

// A blank line alone does not separate Markdown lists of the same marker
// type. Change only the target's delimiter, never a neighbor's source.
func (idx Index) freeDelimiter(source string, group int, ordered bool) string {
	options := "-*+"
	if ordered {
		options = ".)"
	}
	for _, i := range []int{group - 1, group + 1} {
		if i < 0 || i >= len(idx.Groups) || idx.Groups[i].Ordered != ordered {
			continue
		}
		lo, hi := idx.Groups[min(i, group)], idx.Groups[max(i, group)]
		end, start := idx.Items[lo.Limit-1].End, idx.Items[hi.First].Line
		if end > start || start > len(source) || strings.TrimSpace(source[end:start]) != "" {
			continue
		}
		neighbor := idx.Items[idx.Groups[i].First]
		if neighbor.Content > len(source) {
			return ""
		}
		token := strings.TrimSpace(source[neighbor.Start:neighbor.Content])
		if token != "" {
			options = strings.ReplaceAll(options, token[len(token)-1:], "")
		}
	}
	if options == "" {
		return ""
	}
	return options[:1]
}
