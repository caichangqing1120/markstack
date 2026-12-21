package command_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	_ "markstack/cmd/markstack/editoradapter"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
)

func listSpanAt(t *testing.T, source string, at int) markdownedit.Span {
	t.Helper()
	var found markdownedit.Span
	var visit func([]markdownedit.Skeleton)
	visit = func(nodes []markdownedit.Skeleton) {
		for _, node := range nodes {
			if node.Kind == "List" && node.Span.Start <= at && at < node.Span.End {
				found = node.Span
			}
			visit(node.Children)
		}
	}
	visit(markdownedit.ParseSnapshot([]byte(source)).Skeleton)
	if found.End == 0 {
		t.Fatalf("no parsed list at %d: %+v", at, markdownedit.ParseSnapshot([]byte(source)).Skeleton)
	}
	return found
}

func runMove(t *testing.T, source string, from int, target command.BlockDropTarget, newline, want string) command.Result {
	t.Helper()
	result := command.MoveBlockUnit([]byte(source), from, target, newline)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if len(result.Patches) != 0 || result.Snapshot == nil || !bytes.Equal(result.Snapshot.Source, []byte(source)) {
		t.Fatal("move must keep source proof and ordinary patches separate")
	}
	// Open a real mixed-EOL document so the canonical newline is the same
	// policy passed to the command rather than the draft's default LF.
	file := filepath.Join(t.TempDir(), "move.md")
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	s := session.New()
	d, err := s.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	after := text.Range{Start: utf8.RuneCountInString(want[:result.Sel.Anchor]), End: utf8.RuneCountInString(want[:result.Sel.Head])}
	if err := d.ApplySourceSliceEdits(string(result.Snapshot.Source), result.SourceEdits, text.Range{}, after); err != nil || d.Text() != want {
		t.Fatalf("move bytes=%q\nwant      =%q\nerror=%v", d.Text(), want, err)
	}
	if err := result.Sel.Validate(want); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	if d.Text() != source || d.Editor.CanUndo() {
		t.Fatalf("move did not Undo atomically: %q", d.Text())
	}
	d.Editor.Redo()
	if d.Text() != want {
		t.Fatalf("move did not Redo exact bytes: %q", d.Text())
	}
	return result
}

func TestMoveBlockUnitCarriesWholeListSubtreeAndKeepsMixedRawBytes(t *testing.T) {
	branch := "+ parent\r\n  continued\n\r\n  second paragraph\r\n  - child\n    * grandchild\r\n\r\n  ```go keep-info\n  code := `<raw>`\r\n  ```\n\r\n  <unknown data-x='  keep '>\r\n  content &amp; text\n  </unknown>"
	source := branch + "\r\n+ sibling\r\n\r\nTail"
	span := listSpanAt(t, source, strings.Index(source, "parent"))
	want := "+ sibling\r\n" + branch + "\r\n\r\nTail"
	runMove(t, source, strings.Index(source, "parent"), command.BlockDropTarget{BeforeByte: span.End, ListSpan: span}, "\r\n", want)
}

func TestMoveBlockUnitPreservesNumberingMarkerBytesAndNoEOFNewline(t *testing.T) {
	source := "7)  first\r\n8)  second\n9)  last"
	span := listSpanAt(t, source, 0)
	runMove(t, source, strings.Index(source, "last"), command.BlockDropTarget{BeforeByte: 0, ListSpan: span}, "\r\n", "9)  last\r\n7)  first\r\n8)  second")
}

func TestMoveBlockUnitKeepsExistingIndentNumberAndCheckboxSpacingWhenUnnecessary(t *testing.T) {
	for _, tc := range []struct {
		name, source, selected, destination, want string
		tail                                      bool
	}{
		{"same list indent", "- first\n - second\n- last", "second", "first", " - second\n- first\n- last", false},
		{"same ordered delimiter", "12) moved\n\n# Gap\n\n7) target", "moved", "target", "# Gap\n\n7) target\n12) moved", true},
		{"checkbox removes one delimiter space", "- [X]  done\n\n# Gap\n\n+ target", "done", "target", "# Gap\n\n+ target\n+  done", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			span := listSpanAt(t, tc.source, strings.Index(tc.source, tc.destination))
			before := span.Start
			if tc.tail {
				before = span.End
			}
			runMove(t, tc.source, strings.Index(tc.source, tc.selected), command.BlockDropTarget{BeforeByte: before, ListSpan: span}, "\n", tc.want)
		})
	}
}

func TestMoveBlockUnitAdaptsOnlyMovedListItemAtExplicitFirstAndLastSlots(t *testing.T) {
	for _, tc := range []struct {
		name, source, destination, want string
		tail                            bool
	}{
		{"normal to task first", "- ordinary\n\n# Gap\n\n+ [x] task", "task", "# Gap\n\n+ [ ] ordinary\n+ [x] task", false},
		{"normal to task last", "- ordinary\n\n# Gap\n\n+ [x] task", "task", "# Gap\n\n+ [x] task\n+ [ ] ordinary", true},
		{"task to normal", "- [X] done\n\n# Gap\n\n+ plain", "plain", "# Gap\n\n+ plain\n+ done", true},
		{"bullet to numbered with subtree", "+ parent\n  - child\n\n# Gap\n\n7) target\n8) last", "target", "# Gap\n\n7) parent\n   - child\n7) target\n8) last", false},
		{"adjacent lists first slot", "- ordinary\n\n+ [x] task", "task", "+ [ ] ordinary\n+ [x] task", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := strings.Index(tc.source, tc.destination)
			span := listSpanAt(t, tc.source, at)
			before := span.Start
			if tc.tail {
				before = span.End
			}
			runMove(t, tc.source, 2, command.BlockDropTarget{BeforeByte: before, ListSpan: span}, "\n", tc.want)
		})
	}
}

func TestMoveBlockUnitAdjacentListTailOwnsTheGapExplicitly(t *testing.T) {
	source := "+ [x] target\n\n- moved"
	span := listSpanAt(t, source, strings.Index(source, "target"))
	runMove(t, source, strings.Index(source, "moved"), command.BlockDropTarget{BeforeByte: span.End, ListSpan: span}, "\n", "+ [x] target\n+ [ ] moved")
}

func TestMoveBlockUnitIndependentParagraphSplitsListWithoutRewritingSiblings(t *testing.T) {
	source := "paragraph **raw**\n\n+  first\n+  second\n"
	runMove(t, source, 0, command.BlockDropTarget{BeforeByte: strings.Index(source, "+  second")}, "\n", "+  first\n\nparagraph **raw**\n\n+  second\n")
}

func TestMoveBlockUnitNestedSourceReindentsDescendantsOnly(t *testing.T) {
	source := "- root\n  - child\n    - grand\n- peer\n\nTail"
	destination := listSpanAt(t, source, 0)
	runMove(t, source, strings.Index(source, "child"), command.BlockDropTarget{BeforeByte: strings.Index(source, "- peer"), ListSpan: destination}, "\n", "- root\n- child\n  - grand\n- peer\n\nTail")
}

func TestMoveBlockUnitRejectsAmbiguousTargetDescendantAndFrontMatter(t *testing.T) {
	source := "---\ntitle: keep\n---\n\n- parent\n  - child\n- sibling\n\nTail"
	span := listSpanAt(t, source, strings.Index(source, "parent"))
	for _, tc := range []struct {
		name   string
		from   int
		target command.BlockDropTarget
	}{
		{"front matter", 0, command.BlockDropTarget{BeforeByte: len(source)}},
		{"before front matter", strings.Index(source, "parent"), command.BlockDropTarget{BeforeByte: 0}},
		{"own descendant", strings.Index(source, "parent"), command.BlockDropTarget{BeforeByte: strings.Index(source, "  - child"), ListSpan: span}},
		{"fake list identity", strings.Index(source, "sibling"), command.BlockDropTarget{BeforeByte: span.Start, ListSpan: markdownedit.Span{Start: span.Start, End: span.End - 1}}},
		{"inside text", strings.Index(source, "sibling"), command.BlockDropTarget{BeforeByte: strings.Index(source, "parent") + 1, ListSpan: span}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := command.MoveBlockUnit([]byte(source), tc.from, tc.target, "\n")
			if result.Err == nil || len(result.Patches) != 0 || len(result.SourceEdits) != 0 {
				t.Fatalf("unsafe move accepted: %+v", result)
			}
		})
	}
}

func TestMoveBlockUnitOriginalSlotReturnsNoTransaction(t *testing.T) {
	source := "- parent\n  - child\n- sibling"
	span := listSpanAt(t, source, 0)
	for _, before := range []int{0, strings.Index(source, "- sibling")} {
		result := command.MoveBlockUnit([]byte(source), 2, command.BlockDropTarget{BeforeByte: before, ListSpan: span}, "\n")
		if result.Err != nil || len(result.Patches) != 0 || len(result.SourceEdits) != 0 {
			t.Fatalf("original slot created a transaction: %+v", result)
		}
	}
	source = "+ [x] only"
	span = listSpanAt(t, source, 0)
	for _, before := range []int{span.Start, span.End} {
		result := command.MoveBlockUnit([]byte(source), 6, command.BlockDropTarget{BeforeByte: before, ListSpan: span}, "\n")
		if result.Err != nil || len(result.SourceEdits) != 0 {
			t.Fatalf("single-item original slot changed: %+v", result)
		}
	}
}

func TestMoveBlockUnitAllSiblingSlotsRemainAtomicForLFCRLFAndEOF(t *testing.T) {
	units := []string{"- [X] first\n  - child\n    - grandchild", "- [ ] second", "- [x] third", "- [ ] last"}
	for _, nl := range []string{"\n", "\r\n"} {
		for _, eof := range []string{"", nl, nl + nl} {
			source := strings.ReplaceAll(strings.Join(units, "\n")+strings.ReplaceAll(eof, "\r\n", "\n"), "\n", nl)
			for from := range units {
				for slot := 0; slot <= len(units); slot++ {
					if slot == from || slot == from+1 {
						continue
					}
					t.Run(fmt.Sprintf("nl%d/eof%d/%d-to-%d", len(nl), len(eof), from, slot), func(t *testing.T) {
						span := listSpanAt(t, source, 0)
						target := span.End
						if slot < len(units) {
							target = strings.Index(source, strings.Split(units[slot], "\n")[0])
						}
						var reordered []string
						for i := 0; i <= len(units); i++ {
							if i == slot {
								reordered = append(reordered, units[from])
							}
							if i < len(units) && i != from {
								reordered = append(reordered, units[i])
							}
						}
						want := strings.ReplaceAll(strings.Join(reordered, "\n"), "\n", nl) + eof
						position := strings.Index(source, strings.Split(units[from], "\n")[0]) + 6
						runMove(t, source, position, command.BlockDropTarget{BeforeByte: target, ListSpan: span}, nl, want)
					})
				}
			}
		}
	}
}

func TestMoveBlockUnitKeepsBOMFrontMatterAndUnknownHTMLRaw(t *testing.T) {
	source := "\ufeff---\r\ntitle: keep\r\n---\r\n\r\n<unknown data-x='  keep '>原样 &amp;</unknown>\r\n\r\n# Heading\n\nTail"
	from := strings.Index(source, "<unknown")
	want := "\ufeff---\r\ntitle: keep\r\n---\r\n\r\n# Heading\n\nTail\r\n\r\n<unknown data-x='  keep '>原样 &amp;</unknown>"
	result := command.MoveBlockUnit([]byte(source), from, command.BlockDropTarget{BeforeByte: len(source)}, "\r\n")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	// BOM is normally held by the session snapshot, but the pure command must
	// also keep it stationary when supplied an explicit BOM-bearing source.
	var output []byte
	at := 0
	for _, edit := range result.SourceEdits {
		output = append(output, source[at:edit.Start]...)
		for _, fragment := range edit.Fragments {
			output = append(output, source[fragment.Start:fragment.End]...)
			output = append(output, fragment.Suffix...)
		}
		at = edit.End
	}
	output = append(output, source[at:]...)
	if string(output) != want {
		t.Fatalf("HTML/BOM bytes=%q\nwant=%q", output, want)
	}
}

func TestMoveBlockUnitRefusesUnclosedCardThatWouldSwallowOtherBlocks(t *testing.T) {
	source := "# Keep\n\nTail\n\n```unknown\nraw\n"
	result := command.MoveBlockUnit([]byte(source), strings.Index(source, "```"), command.BlockDropTarget{BeforeByte: 0}, "\n")
	if result.Err == nil || len(result.SourceEdits) != 0 {
		t.Fatalf("unsafe card move=%+v", result)
	}
}

func TestMoveBlockUnitStandaloneListRetainsIncidentalRootIndent(t *testing.T) {
	source := " - item\n\n# Heading\n\nTail"
	runMove(t, source, 3, command.BlockDropTarget{BeforeByte: len(source)}, "\n", "# Heading\n\nTail\n\n - item")
}

func TestMoveBlockUnitStandaloneTailRetainsOriginalTrailingBlankLines(t *testing.T) {
	source := "first\r\n\r\nmiddle\r\n\r\nlast\n\r\n"
	runMove(t, source, 0, command.BlockDropTarget{BeforeByte: len(source)}, "\r\n", "middle\r\n\r\nlast\n\r\nfirst\n\r\n")
}
