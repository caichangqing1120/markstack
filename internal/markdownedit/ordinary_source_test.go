package markdownedit

import (
	"strings"
	"testing"
)

func TestOrdinaryPatchRefusesStaleSourceAndInvalidText(t *testing.T) {
	for _, pair := range [][2]string{
		{"**甲**\n\nA\n", "**甲**\n\nB\n"},
		{"[甲](old)\n", "[甲](new)\n"},
		{"前 **甲** 后\n", "前 ~~甲~~ 后\n"},
	} {
		initial := ParseSnapshot([]byte(pair[0]))
		block := initial.Blocks[0]
		edit := "乙" + block.Visible
		if _, ok := PlanOrdinaryBlockPatch(initial.Source, block, edit); !ok {
			t.Fatalf("fresh styled patch rejected for %q", pair[0])
		}
		if p, ok := PlanOrdinaryBlockPatch([]byte(pair[1]), block, edit); ok {
			t.Errorf("stale block produced patch %+v for different source %q", p, pair[1])
		}
		if _, ok := PlanOrdinaryBlockPatch(initial.Source, block, "\xff"+block.Visible); ok {
			t.Errorf("invalid UTF-8 accepted for %q", pair[0])
		}
	}
}

func TestListClearedRightAfterParagraphMatchesFullReparse(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n"} {
		source := "text" + newline + "+ 1" + newline
		initial := ParseSnapshot([]byte(source))
		at := len("text" + newline + "+ ")
		if edited, err := initial.Reparse(at, at+1, "  ", true); err == nil || edited != nil {
			t.Fatal("ordinary list edit would silently merge the preceding paragraph")
		}
		// When the caller explicitly owns both blocks the merge is valid.
		edited, err := initial.ReparseAffected(at, at+1, "  ", true, Span{0, len(source)})
		if err != nil {
			t.Fatal(err)
		}
		full := ParseSnapshot([]byte("text" + newline + "+   " + newline))
		if !sameSkeleton(edited.Skeleton, full.Skeleton) || len(edited.Blocks) != len(full.Blocks) {
			t.Errorf("empty bullet after paragraph: incremental=%+v full=%+v", edited.Skeleton, full.Skeleton)
		}
	}
}

func TestLocalReparseRespectsSurroundingMarkdown(t *testing.T) {
	for _, tc := range []struct {
		name, source, marker, insert string
	}{
		{"trailing empty bullet", "- [ ] task\n- \nnext\n\n", "task", "甲"},
		{"nested fence", "- [ ] task\n- ~~~go\n\n<details>\n\nbody\n\n</details>\n", "task", "甲"},
		{"indent after list", "- list\n\nplain text\n", "plain", "  "},
		{"indent styled text after list", "- list\n\nabc **bold**\n", "abc", "  "},
		{"new front matter", "\ufeff---\n\nabc **bold**\n\n---\n\nbody\n", " **", ":"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initial := ParseSnapshot([]byte(tc.source))
			from := strings.Index(tc.source, tc.marker)
			next, err := initial.ReparseAffected(from, from, tc.insert, true, Span{0, len(tc.source)})
			if err != nil {
				t.Fatal(err)
			}
			full := ParseSnapshot([]byte(tc.source[:from] + tc.insert + tc.source[from:]))
			equalSnapshotFields(t, next, full)
		})
	}
}
