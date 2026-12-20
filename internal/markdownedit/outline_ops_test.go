package markdownedit

import (
	"strings"
	"testing"

	"github.com/yuin/goldmark/ast"
)

// parseTestOutlineHeadings parses Markdown headings from source using goldmark
// (handling both ATX and Setext headings, BOM, CRLF/LF) so outline_ops tests
// verify real parser round-trips as well as exact byte patches.
func parseTestOutlineHeadings(source string) []OutlineHeading {
	body := source
	bomOffset := 0
	if strings.HasPrefix(source, outlineUTF8BOM) {
		body = source[len(outlineUTF8BOM):]
		bomOffset = len(outlineUTF8BOM)
	}
	raw := []byte(body)
	reader, _, _ := projectionReader(raw)
	root := parser.Parser().Parse(reader)
	var headings []OutlineHeading
	for child := root.FirstChild(); child != nil; child = child.NextSibling() {
		heading, ok := child.(*ast.Heading)
		if !ok {
			continue
		}
		lines := heading.Lines()
		start := -1
		if lines.Len() > 0 {
			firstSeg := lines.At(0)
			lineStart := firstSeg.Start
			for lineStart > 0 && raw[lineStart-1] != '\n' && raw[lineStart-1] != '\r' {
				lineStart--
			}
			start = lineStart + bomOffset
		}
		if start < 0 {
			continue
		}
		headings = append(headings, OutlineHeading{
			Start: start,
			Level: heading.Level,
		})
	}
	return headings
}

func TestH41PlanOutlineMoveLosslessAndBoundaries(t *testing.T) {
	t.Run("UTF8_BOM_CRLF_NoTrailingNewline_DropBefore_And_DropAfter", func(t *testing.T) {
		src := outlineUTF8BOM + "# First\r\nBody 1\r\n# Second\r\nBody 2"
		// Test with heading[0].Start == 0 (BOM prefix at start 0) explicitly.
		headings := []OutlineHeading{
			{Start: 0, Level: 1},
			{Start: strings.Index(src, "# Second"), Level: 1},
		}

		// Move Second before First (DropBefore).
		plan, ok := PlanOutlineMove(src, "\r\n", headings, 1, 0, DropBefore)
		if !ok {
			t.Fatal("PlanOutlineMove(1 -> before 0) returned ok=false")
		}
		got, applied := ApplyOutlinePatches(src, plan.Patches)
		if !applied {
			t.Fatalf("ApplyOutlinePatches failed: %+v", plan.Patches)
		}
		want := outlineUTF8BOM + "# Second\r\nBody 2\r\n# First\r\nBody 1"
		if got != want {
			t.Fatalf("DropBefore mismatch:\ngot:  %q\nwant: %q", got, want)
		}
		if !strings.HasPrefix(got, outlineUTF8BOM) || strings.Count(got, outlineUTF8BOM) != 1 {
			t.Fatalf("BOM was lost or moved into body: %q", got)
		}
		if plan.DestStart != len(outlineUTF8BOM) {
			t.Fatalf("DestStart = %d, want %d", plan.DestStart, len(outlineUTF8BOM))
		}

		// Move First (index 0) after Second (index 1) from original source.
		planAfter, ok := PlanOutlineMove(src, "\r\n", headings, 0, 1, DropAfter)
		if !ok {
			t.Fatal("PlanOutlineMove(0 -> after 1) returned ok=false")
		}
		gotAfter, applied := ApplyOutlinePatches(src, planAfter.Patches)
		if !applied {
			t.Fatalf("ApplyOutlinePatches failed: %+v", planAfter.Patches)
		}
		if gotAfter != want {
			t.Fatalf("DropAfter mismatch:\ngot:  %q\nwant: %q", gotAfter, want)
		}
		if gotAfter[planAfter.DestStart:planAfter.DestStart+7] != "# First" {
			t.Fatalf("DestStart=%d does not point to # First: %q", planAfter.DestStart, gotAfter[planAfter.DestStart:])
		}
	})

	t.Run("NestedSubtree_DropBefore_DropAfter_DropInto", func(t *testing.T) {
		src := "# Ch1\nIntro 1\n## Sec1A\nBody 1A\n### Sub1A\nDeep 1A\n# Ch2\nIntro 2\n## Sec2A\nBody 2A\n"
		headings := parseTestOutlineHeadings(src)
		if len(headings) != 5 {
			t.Fatalf("expected 5 headings, got %d", len(headings))
		}

		// DropInto: move Sec1A (idx=1, H2+H3 subtree) into Ch2 (idx=3, H1 -> desired H2, delta=0).
		planInto, ok := PlanOutlineMove(src, "\n", headings, 1, 3, DropInto)
		if !ok {
			t.Fatal("PlanOutlineMove(Sec1A into Ch2) returned ok=false")
		}
		gotInto, applied := ApplyOutlinePatches(src, planInto.Patches)
		if !applied {
			t.Fatalf("ApplyOutlinePatches failed: %+v", planInto.Patches)
		}
		wantInto := "# Ch1\nIntro 1\n# Ch2\nIntro 2\n## Sec2A\nBody 2A\n## Sec1A\nBody 1A\n### Sub1A\nDeep 1A\n"
		if gotInto != wantInto {
			t.Fatalf("DropInto mismatch:\ngot:\n%s\nwant:\n%s", gotInto, wantInto)
		}

		// DropInto deeper: move Sec1A (H2+H3) into Sec2A (idx=4, H2 -> desired H3, delta=+1 -> H3+H4).
		planDeeper, ok := PlanOutlineMove(src, "\n", headings, 1, 4, DropInto)
		if !ok {
			t.Fatal("PlanOutlineMove(Sec1A into Sec2A) returned ok=false")
		}
		gotDeeper, applied := ApplyOutlinePatches(src, planDeeper.Patches)
		if !applied {
			t.Fatalf("ApplyOutlinePatches failed: %+v", planDeeper.Patches)
		}
		wantDeeper := "# Ch1\nIntro 1\n# Ch2\nIntro 2\n## Sec2A\nBody 2A\n### Sec1A\nBody 1A\n#### Sub1A\nDeep 1A\n"
		if gotDeeper != wantDeeper {
			t.Fatalf("DropInto deeper mismatch:\ngot:\n%s\nwant:\n%s", gotDeeper, wantDeeper)
		}

		// DropBefore across levels: move Sub1A (idx=2, H3) before Ch2 (idx=3, H1 -> desired H1, delta=-2).
		planPromoteMove, ok := PlanOutlineMove(src, "\n", headings, 2, 3, DropBefore)
		if !ok {
			t.Fatal("PlanOutlineMove(Sub1A before Ch2) returned ok=false")
		}
		gotPromoteMove, applied := ApplyOutlinePatches(src, planPromoteMove.Patches)
		if !applied {
			t.Fatalf("ApplyOutlinePatches failed: %+v", planPromoteMove.Patches)
		}
		wantPromoteMove := "# Ch1\nIntro 1\n## Sec1A\nBody 1A\n# Sub1A\nDeep 1A\n# Ch2\nIntro 2\n## Sec2A\nBody 2A\n"
		if gotPromoteMove != wantPromoteMove {
			t.Fatalf("cross-level DropBefore mismatch:\ngot:\n%s\nwant:\n%s", gotPromoteMove, wantPromoteMove)
		}
	})

	t.Run("RejectSelfAndDescendant", func(t *testing.T) {
		src := "# Root\n## Child\n### Grandchild\n# Other\n"
		headings := parseTestOutlineHeadings(src)
		for _, placement := range []OutlineDropPlacement{DropBefore, DropAfter, DropInto} {
			for _, target := range []int{0, 1, 2} {
				if _, ok := PlanOutlineMove(src, "\n", headings, 0, target, placement); ok {
					t.Fatalf("expected rejection moving root(0) onto self/descendant(%d) placement=%d", target, placement)
				}
			}
		}
	})

	t.Run("RejectDropIntoExceedingH6Atomically", func(t *testing.T) {
		// Moving H2->H3->H4 (depth span 2) into H5 would require H6->H7->H8 -> must reject!
		src := "## Branch\n### Mid\n#### Leaf\n##### TargetH5\nBody\n"
		headings := parseTestOutlineHeadings(src)
		if _, ok := PlanOutlineMove(src, "\n", headings, 0, 3, DropInto); ok {
			t.Fatal("expected DropInto exceeding H6 to be rejected atomically")
		}
		// Moving single H2 into H6 would require H7 -> must reject!
		src2 := "## One\n###### Six\n"
		headings2 := parseTestOutlineHeadings(src2)
		if _, ok := PlanOutlineMove(src2, "\n", headings2, 0, 1, DropInto); ok {
			t.Fatal("expected DropInto H6 to be rejected atomically")
		}
		// Moving H2->H3 into an unrelated H4 requires H5->H6 -> allowed!
		src3 := "#### TargetH4\nBody\n## Branch\n### Leaf\n"
		headings3 := parseTestOutlineHeadings(src3)
		plan, ok := PlanOutlineMove(src3, "\n", headings3, 1, 0, DropInto)
		if !ok {
			t.Fatal("expected DropInto landing exactly on H5->H6 to succeed")
		}
		got, applied := ApplyOutlinePatches(src3, plan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		want := "#### TargetH4\nBody\n##### Branch\n###### Leaf\n"
		if got != want {
			t.Fatalf("exact H6 boundary DropInto mismatch:\ngot:\n%s\nwant:\n%s", got, want)
		}

		// Moving H2->H3 forward into an unrelated H4 under another H1 -> allowed!
		src4 := "## Branch\n### Leaf\n# Sep\n#### TargetH4\nBody\n"
		headings4 := parseTestOutlineHeadings(src4)
		plan4, ok := PlanOutlineMove(src4, "\n", headings4, 0, 3, DropInto)
		if !ok {
			t.Fatal("expected forward DropInto landing on H5->H6 to succeed")
		}
		got4, applied := ApplyOutlinePatches(src4, plan4.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		want4 := "# Sep\n#### TargetH4\nBody\n##### Branch\n###### Leaf\n"
		if got4 != want4 {
			t.Fatalf("forward DropInto H6 boundary mismatch:\ngot:\n%s\nwant:\n%s", got4, want4)
		}
	})

	t.Run("UntouchedMiddleBytesPreserved", func(t *testing.T) {
		middle := "## Middle\n<!-- opaque --> `raw` **keep** 中文 untouched\n\n"
		src := "## First\nBody 1\n" + middle + "## Last\nBody 3\n"
		headings := parseTestOutlineHeadings(src)
		plan, ok := PlanOutlineMove(src, "\n", headings, 2, 0, DropBefore)
		if !ok {
			t.Fatal("PlanOutlineMove failed")
		}
		middleStart := strings.Index(src, middle)
		middleEnd := middleStart + len(middle)
		for _, p := range plan.Patches {
			if p.End > middleStart && p.Start < middleEnd {
				t.Fatalf("patch %+v overlapped untouched middle [%d,%d)", p, middleStart, middleEnd)
			}
		}
		got, applied := ApplyOutlinePatches(src, plan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		if !strings.Contains(got, middle) {
			t.Fatalf("untouched middle bytes altered:\n%s", got)
		}
	})

	t.Run("FrontMatterPreservedBeforeFirstHeading", func(t *testing.T) {
		fm := "---\ntitle: Demo\n---\n\nLead paragraph.\n\n"
		src := fm + "# A\nBody A\n# B\nBody B"
		headings := parseTestOutlineHeadings(src)
		plan, ok := PlanOutlineMove(src, "\n", headings, 1, 0, DropBefore)
		if !ok {
			t.Fatal("PlanOutlineMove failed")
		}
		got, applied := ApplyOutlinePatches(src, plan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		want := fm + "# B\nBody B\n# A\nBody A"
		if got != want {
			t.Fatalf("front matter move mismatch:\ngot:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("NoOpMovesRejected", func(t *testing.T) {
		src := "# A\nBody A\n# B\nBody B\n"
		headings := parseTestOutlineHeadings(src)
		if _, ok := PlanOutlineMove(src, "\n", headings, 0, 1, DropBefore); ok {
			t.Fatal("expected A DropBefore B (already directly before at same level) to be no-op")
		}
		if _, ok := PlanOutlineMove(src, "\n", headings, 1, 0, DropAfter); ok {
			t.Fatal("expected B DropAfter A (already directly after at same level) to be no-op")
		}
	})
}

func TestH42PlanOutlineSubtreeShiftAndSetext(t *testing.T) {
	t.Run("PromoteAndDemoteNestedSubtree", func(t *testing.T) {
		src := "## A\nBody A\n### A1\nBody A1\n#### A1a\nBody A1a\n## B\nBody B\n"
		headings := parseTestOutlineHeadings(src)

		// Promote: H2->H3->H4 => H1->H2->H3.
		promPlan, ok := PlanOutlineSubtreeShift(src, "\n", headings, 0, -1)
		if !ok {
			t.Fatal("Promote failed")
		}
		gotProm, applied := ApplyOutlinePatches(src, promPlan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches(Promote) failed")
		}
		wantProm := "# A\nBody A\n## A1\nBody A1\n### A1a\nBody A1a\n## B\nBody B\n"
		if gotProm != wantProm {
			t.Fatalf("Promote mismatch:\ngot:\n%s\nwant:\n%s", gotProm, wantProm)
		}

		// Demote: H2->H3->H4 => H3->H4->H5.
		demPlan, ok := PlanOutlineSubtreeShift(src, "\n", headings, 0, 1)
		if !ok {
			t.Fatal("Demote failed")
		}
		gotDem, applied := ApplyOutlinePatches(src, demPlan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches(Demote) failed")
		}
		wantDem := "### A\nBody A\n#### A1\nBody A1\n##### A1a\nBody A1a\n## B\nBody B\n"
		if gotDem != wantDem {
			t.Fatalf("Demote mismatch:\ngot:\n%s\nwant:\n%s", gotDem, wantDem)
		}
	})

	t.Run("SetextConversionToATXWithCRLF", func(t *testing.T) {
		src := "Main Section\r\n------------\r\nBody text\r\n### Sub\r\nSub body\r\n"
		headings := parseTestOutlineHeadings(src)
		if len(headings) != 2 || headings[0].Level != 2 || headings[1].Level != 3 {
			t.Fatalf("unexpected setext headings: %+v", headings)
		}

		// Demote Setext H2 -> ATX H3, child H3 -> H4.
		demPlan, ok := PlanOutlineSubtreeShift(src, "\r\n", headings, 0, 1)
		if !ok {
			t.Fatal("Demote Setext failed")
		}
		gotDem, applied := ApplyOutlinePatches(src, demPlan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		wantDem := "### Main Section\r\nBody text\r\n#### Sub\r\nSub body\r\n"
		if gotDem != wantDem {
			t.Fatalf("Demote Setext mismatch:\ngot:  %q\nwant: %q", gotDem, wantDem)
		}

		// Promote Setext H2 -> ATX H1, child H3 -> H2.
		promPlan, ok := PlanOutlineSubtreeShift(src, "\r\n", headings, 0, -1)
		if !ok {
			t.Fatal("Promote Setext failed")
		}
		gotProm, applied := ApplyOutlinePatches(src, promPlan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		wantProm := "# Main Section\r\nBody text\r\n## Sub\r\nSub body\r\n"
		if gotProm != wantProm {
			t.Fatalf("Promote Setext mismatch:\ngot:  %q\nwant: %q", gotProm, wantProm)
		}
	})

	t.Run("SetextH1DemoteAndUntouchedWhenMovingSameLevel", func(t *testing.T) {
		src := "Title One\n=========\nBody 1\n\nTitle Two\n=========\nBody 2\n\n"
		headings := parseTestOutlineHeadings(src)

		// Moving same level keeps Setext syntax completely intact.
		movePlan, ok := PlanOutlineMove(src, "\n", headings, 1, 0, DropBefore)
		if !ok {
			t.Fatal("same-level Setext move failed")
		}
		gotMove, applied := ApplyOutlinePatches(src, movePlan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		wantMove := "Title Two\n=========\nBody 2\n\nTitle One\n=========\nBody 1\n\n"
		if gotMove != wantMove {
			t.Fatalf("same-level Setext move altered syntax:\ngot:\n%s\nwant:\n%s", gotMove, wantMove)
		}

		// DropInto converts moved Setext H1 -> ATX H2.
		intoPlan, ok := PlanOutlineMove(src, "\n", headings, 1, 0, DropInto)
		if !ok {
			t.Fatal("DropInto Setext failed")
		}
		gotInto, applied := ApplyOutlinePatches(src, intoPlan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		wantInto := "Title One\n=========\nBody 1\n\n## Title Two\nBody 2\n\n"
		if gotInto != wantInto {
			t.Fatalf("DropInto Setext mismatch:\ngot:\n%s\nwant:\n%s", gotInto, wantInto)
		}
	})

	t.Run("AtomicBoundaryRejectionAtH1AndH6", func(t *testing.T) {
		srcH1 := "# Top\n## Child\n"
		h1 := parseTestOutlineHeadings(srcH1)
		if _, ok := PlanOutlineSubtreeShift(srcH1, "\n", h1, 0, -1); ok {
			t.Fatal("expected Promote on H1 root to be rejected atomically")
		}

		srcH6 := "## Parent\n### Mid\n###### Deepest\n"
		h6 := parseTestOutlineHeadings(srcH6)
		if _, ok := PlanOutlineSubtreeShift(srcH6, "\n", h6, 0, 1); ok {
			t.Fatal("expected Demote when descendant is H6 to be rejected atomically")
		}
		if CanShiftOutlineSubtree(h6, 0, 1) {
			t.Fatal("CanShiftOutlineSubtree should return false when descendant is H6")
		}
		if !CanShiftOutlineSubtree(h6, 0, -1) {
			t.Fatal("CanShiftOutlineSubtree should allow Promote for H2->H3->H6")
		}
	})

	t.Run("BOMPreservedOnSubtreeShift", func(t *testing.T) {
		src := outlineUTF8BOM + "## First\n### Child\n"
		headings := []OutlineHeading{
			{Start: 0, Level: 2},
			{Start: strings.Index(src, "### Child"), Level: 3},
		}
		plan, ok := PlanOutlineSubtreeShift(src, "\n", headings, 0, -1)
		if !ok {
			t.Fatal("Promote with BOM failed")
		}
		got, applied := ApplyOutlinePatches(src, plan.Patches)
		if !applied {
			t.Fatal("ApplyOutlinePatches failed")
		}
		want := outlineUTF8BOM + "# First\n## Child\n"
		if got != want {
			t.Fatalf("BOM shift mismatch:\ngot:  %q\nwant: %q", got, want)
		}
	})

	t.Run("OutlineMovePermutation", func(t *testing.T) {
		// 0: # A, 1: ## A1, 2: # B, 3: ## B1, 4: # C
		headings := []OutlineHeading{
			{Start: 0, Level: 1},
			{Start: 10, Level: 2},
			{Start: 20, Level: 1},
			{Start: 30, Level: 2},
			{Start: 40, Level: 1},
		}
		// Move [0,2) (# A + ## A1) after # B ([2,4)) -> [2, 3, 0, 1, 4]
		perm := OutlineMovePermutation(headings, 0, 2, DropAfter)
		want := []int{2, 3, 0, 1, 4}
		if len(perm) != len(want) {
			t.Fatalf("perm len=%d, want %d", len(perm), len(want))
		}
		for i := range want {
			if perm[i] != want[i] {
				t.Fatalf("perm=%v, want %v", perm, want)
			}
		}
		// Move # C (4) before # A (0) -> [4, 0, 1, 2, 3]
		perm2 := OutlineMovePermutation(headings, 4, 0, DropBefore)
		want2 := []int{4, 0, 1, 2, 3}
		for i := range want2 {
			if perm2[i] != want2[i] {
				t.Fatalf("perm2=%v, want %v", perm2, want2)
			}
		}
	})
}
