package publication

import (
	"bytes"
	"slices"
	"sort"
	"strings"
)

func (out *ProofFindings) SourceOffset(at int) (int, bool) {
	offset, direct := out.Citations.SourceOffset(at)
	offset, original := out.Embeds.SourceOffset(offset)
	return offset, direct && original
}

// A generated paragraph can only point to its enclosing reference. A repair
// must match the entire unchanged source range byte for byte.
func (out *ProofFindings) MapFindings(source, expanded string) {
	if len(out.Embeds) == 0 && len(out.Citations) == 0 {
		return
	}
	last, line := 0, 1
	for i := range out.Issues {
		issue := &out.Issues[i]
		from, to, direct := out.Citations.SourceRange(issue.Start, issue.End)
		from, to, exact := out.Embeds.SourceRange(from, to)
		if from < 0 || from >= len(source) {
			issue.Start, issue.End, issue.Line = -1, -1, 0
			issue.Generated, issue.Replacement = true, ""
			continue
		}
		if !direct || !exact || to < from || to > len(source) || source[from:to] != expanded[issue.Start:issue.End] {
			to = from
			issue.Generated, issue.Replacement = true, ""
		}
		line += strings.Count(source[last:from], "\n")
		last = from
		issue.Start, issue.End, issue.Line = from, to, line
	}
}

// Image aliases replace destinations inside a line. Walk both versions once
// and translate only verified line starts. Includes and citations are handled
// by the caller because they may insert whole paragraphs.
func ProofSourceOffsets(starts []int, prepared []byte, source string) []int {
	if string(prepared) == source {
		return starts
	}
	if bytes.Count(prepared, []byte{'\n'}) != strings.Count(source, "\n") {
		return nil
	}
	mapped := slices.Clone(starts)
	rendered, raw := 0, 0
	for i, pos := range starts {
		if pos < 0 {
			continue
		}
		if pos < rendered || pos >= len(prepared) {
			return nil
		}
		for rendered < pos {
			a := bytes.IndexByte(prepared[rendered:pos], '\n')
			b := strings.IndexByte(source[raw:], '\n')
			if a < 0 || b < 0 {
				return nil
			}
			rendered += a + 1
			raw += b + 1
		}
		mapped[i] = raw
	}
	return mapped
}

// Map using checked coordinates before converting the block starts back to
// source offsets. Multiple generated blocks may share a single source line.
func (out *ProofFindings) LocateProofIssues(source string) {
	if len(out.Starts) == 0 || !slices.IsSorted(out.Starts) || len(out.Issues) == 0 && len(out.Proof.Tables) == 0 {
		return
	}
	unique := func(i int) bool {
		return out.Starts[i] >= 0 &&
			(i == 0 || out.Starts[i-1] != out.Starts[i]) &&
			(i+1 == len(out.Starts) || out.Starts[i+1] != out.Starts[i])
	}
	pages := make([]int, len(out.Starts)+1)
	for i, page := range out.Proof.Pages {
		for _, op := range page {
			if !op.Running && op.Block > 0 && op.Block < len(pages) && pages[op.Block] == 0 {
				pages[op.Block] = i + 1
			}
		}
	}
	for i := range out.Issues {
		issue := &out.Issues[i]
		block := sort.Search(len(out.Starts), func(j int) bool { return out.Starts[j] > issue.CheckedStart })
		if block > 0 && unique(block-1) {
			issue.Block, issue.Page = block, pages[block]
		}
	}
	// A column count is only a hint before layout. Keep it when we don't
	// have a complete proof, and use measured cell widths when we do.
	reported := make(map[int]bool)
	out.Issues = slices.DeleteFunc(out.Issues, func(issue Issue) bool {
		if issue.Kind == "wide-table" {
			reported[issue.Block] = true
			// Nested tables share their container's block ID. Its last
			// measurement cannot prove that every table in the block fits.
			return issue.Block > 0 && issue.Block <= len(out.Proof.BlockTags) &&
				out.Proof.BlockTags[issue.Block-1] == "table" && out.Proof.Tables[issue.Block].Fits()
		}
		return issue.Kind == "wide-code" && out.Proof.WrappedCode[issue.Block]
	})
	if len(out.Proof.Tables) == 0 {
		return
	}
	// Even a short row can overflow on narrow sheets. Walk source blocks
	// in order so line numbers stay linear and repeated titles are harmless.
	initial := len(out.Issues)
	last, line := 0, 1
	for i := range out.Proof.BlockTags {
		if i >= len(out.Starts) || reported[i+1] || !unique(i) {
			continue
		}
		table := out.Proof.Tables[i+1]
		if !table.Previewed || table.Fits() {
			continue
		}
		if len(out.Issues) >= MaxIssues {
			out.OmittedPageIssues++
			continue
		}
		at, direct := out.SourceOffset(out.Starts[i])
		if at < last || at >= len(source) {
			continue
		}
		line += strings.Count(source[last:at], "\n")
		last = at
		out.Issues = append(out.Issues, Issue{
			Kind: "wide-table", Severity: Warning, Block: i + 1, Page: table.FirstPage,
			Start: at, End: at, Line: line, CheckedStart: out.Starts[i], Generated: !direct,
			ZH: "表格过宽", EN: "Wide table",
		})
	}
	if len(out.Issues) > initial {
		sort.SliceStable(out.Issues, func(i, j int) bool { return out.Issues[i].CheckedStart < out.Issues[j].CheckedStart })
	}
}

func (out *ProofFindings) FindingCount() int {
	return len(out.Issues) + out.OmittedPageIssues
}

func (out *ProofFindings) PageFindings(source string) {
	line, offset := 1, 0
	for i, page := range out.Proof.Pages {
		var last, lastY int
		var heading, singleLine bool
		for _, op := range page {
			if op.Block <= 0 || op.Running || op.Text == "" && op.Image == "" && op.Scene == nil {
				continue
			}
			if op.Block != last {
				lastY, singleLine = int(op.Y*2), true
			} else if int(op.Y*2) != lastY {
				singleLine = false
			}
			last, heading = op.Block, op.Heading
		}
		if last == 0 || last > len(out.Starts) || i+1 >= len(out.Proof.Pages) {
			continue
		}
		var next, count int
		var y float64
		for _, op := range out.Proof.Pages[i+1] {
			if op.Running || op.Block <= 0 || (op.Text == "" && op.Image == "" && op.Scene == nil) {
				continue
			}
			if next == 0 {
				next = op.Block
			}
			if next != op.Block {
				break
			}
			if count == 0 || y != op.Y {
				count++
				y = op.Y
				if count == 2 {
					break
				}
			}
		}
		if next == 0 {
			continue
		}
		// A block that reaches the last partially recorded sheet may continue
		// beyond the proof. Its absence from the issue list is not a resolution.
		out.VerifiedThrough = max(out.VerifiedThrough, min(last, next-1))
		// A continued chart or table is a whole graphical unit, not a lone
		// line of prose. In particular it must not trigger another repair.
		if last == next && last <= len(out.Proof.BlockTags) {
			tag := out.Proof.BlockTags[last-1]
			if tag == "markstack-vector" || tag == "table" && out.Proof.Tables[last].RepeatedHeader {
				continue
			}
		}
		start := out.Starts[last-1]
		if start < 0 || start >= len(source) {
			continue
		}
		issue := Issue{Start: start, End: start, Severity: Warning, Number: i + 1, Page: i + 1, Block: last}
		switch {
		case heading && next != last:
			issue.Kind = "orphan-heading"
			issue.ZH = "第 %d 页末仅有标题"
			issue.EN = "Heading at foot of page %d"
		case last == next && (singleLine || count == 1 && (!out.Proof.Truncated || i+2 < len(out.Proof.Pages))):
			issue.Kind = "orphan-line"
			issue.ZH = "第 %d 页附近有跨页孤行"
			issue.EN = "Isolated line near page %d"
		default:
			continue
		}
		if out.Stranded == nil {
			out.Stranded = make(map[int]bool)
		}
		out.Stranded[last] = true
		if len(out.Issues) >= MaxIssues {
			out.OmittedPageIssues++
			continue
		}
		if start < offset {
			offset, line = 0, 1
		}
		line += strings.Count(source[offset:start], "\n")
		offset = start
		issue.Line = line
		out.Issues = append(out.Issues, issue)
	}
}
