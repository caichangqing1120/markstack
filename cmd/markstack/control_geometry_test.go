package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"markstack/internal/markdownedit"
)

func TestOutlineFoldEdgesDoNotNavigate(t *testing.T) {
	state, driver := testDriver(t)
	const source = "# Chapter\n\nBody\n\n## Subchapter\n\nContents\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, outlineToggleID)
	heading := outlineRowBounds(t, driver, 0)
	if err := driver.Move(heading.X+8, heading.Y+heading.Height/2); err != nil {
		t.Fatal(err)
	}
	for _, opening := range []bool{false, true} {
		row := outlineRowBounds(t, driver, 0)
		button := tableControlHit(t, driver.Snapshot().Hits, outlineBodyFolds.At(0))
		if rectanglesOverlap(row, button.Bounds) {
			t.Errorf("heading intercepts fold control: row=%+v fold=%+v", row, button.Bounds)
		}
		x, y := button.Bounds.X+0.5, button.Bounds.Y+button.Bounds.Height/2
		if opening {
			x = button.Bounds.Right() - 0.5
		}
		if target, ok := driver.HitTest(x, y); !ok || target != button.ID {
			t.Fatalf("edge of fold control hit %v", target)
		}
		if err := driver.Click(x, y); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		after := tableControlHit(t, driver.Snapshot().Hits, button.ID)
		if after.Expanded != opening || state.session.Current().Text() != source {
			t.Fatalf("expected expanded=%v after click, got %+v", opening, after)
		}
	}
}

func TestActiveTaskCheckboxKeepsTextOnEitherSideEditable(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- [x] Body\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	frame := driver.Snapshot()
	check := tableControlHit(t, frame.Hits, taskChecks.At(0))
	if check.Role != gfx.RoleCheckbox || !check.Checked || check.Label == "" {
		t.Fatalf("missing checkbox semantics: %+v", check)
	}
	for _, problem := range headless.CheckLayout(frame) {
		if problem.Kind == headless.LayoutSpill && strings.Contains(problem.Text, "[x]") {
			t.Errorf("task prefix spills into checkbox: %+v", problem)
		}
	}
	y := check.Bounds.Y + check.Bounds.Height/2
	for _, x := range []float32{check.Bounds.X - 1, check.Bounds.Right() + 1} {
		if target, ok := driver.HitTest(x, y); !ok || target != richInputID {
			t.Errorf("expected editable task text at %v, got %v", x, target)
		}
	}
	clickID(t, driver, check.ID)
	if got := state.session.Current().Text(); got != "- [ ] Body\n" || driver.Snapshot().Focused != richInputID {
		t.Fatalf("toggle changed surrounding text or stole focus: %q", got)
	}
}

func TestTableEdgeActionsLeaveTextAndPaneDividersAccessible(t *testing.T) {
	for _, width := range []int{740, 1024} {
		for _, cell := range []int{2, 3} {
			t.Run(fmt.Sprintf("width-%d-cell-%d", width, cell), func(t *testing.T) {
				state, driver := testDriver(t)
				const source = "# Head\n\n| Center | Right |\n| :---: | ---: |\n| middle | data |\n| bottom | last |\n\nTail\n"
				state.session.Current().Replace(source)
				state.panes.Outline = width > 740
				if err := driver.Resize(width, 520); err != nil {
					t.Fatal(err)
				}
				clickID(t, driver, renderedModeID)
				clickID(t, driver, renderedTableCells.At(cell))
				frame := driver.Snapshot()
				cellHit := tableControlHit(t, frame.Hits, tableInputID)
				dividers := []gfx.Hit{tableControlHit(t, frame.Hits, sidebarResizeID)}
				if state.panes.Outline {
					dividers = append(dividers, tableControlHit(t, frame.Hits, outlineResizeID))
				}
				ids := []gfx.ID{tableMoreID, tableCopyID, tableRowGripID, tableColumnGripID, tableActions.At(int(markdownedit.RowBelow)), tableActions.At(int(markdownedit.ColumnRight))}
				for _, hit := range frame.Hits {
					if hit.ID == tableAIActionID {
						ids = append(ids, hit.ID)
					}
				}
				for i, id := range ids {
					action := tableControlHit(t, frame.Hits, id)
					if rectanglesOverlap(action.Bounds, state.table.textBounds) {
						t.Errorf("%v covers cell text %v with %v", id, state.table.textBounds, action.Bounds)
					}
					if rectanglesOverlap(action.Bounds, cellHit.Bounds) && action.Layer <= cellHit.Layer {
						t.Errorf("%v must stay above the cell at the divider", id)
					}
					for _, divider := range dividers {
						if rectanglesOverlap(action.Bounds, divider.Bounds) {
							t.Errorf("%v %v overlaps pane divider %v", id, action.Bounds, divider.Bounds)
						}
					}
					for _, other := range ids[:i] {
						if rectanglesOverlap(action.Bounds, tableControlHit(t, frame.Hits, other).Bounds) {
							t.Errorf("table controls %v and %v overlap", id, other)
						}
					}
					r := action.Bounds
					if target, ok := driver.HitTest(r.X+r.Width/2, r.Y+r.Height/2); !ok || target != id {
						t.Errorf("%v is obstructed by %v", id, target)
					}
				}
				for _, divider := range dividers {
					r := divider.Bounds
					if target, ok := driver.HitTest(r.X+r.Width/2, cellHit.Bounds.Y+5); !ok || target != divider.ID {
						t.Errorf("pane divider %v is obstructed by %v", divider.ID, target)
					}
				}
				clickID(t, driver, tableMoreID)
				if !state.table.moreOpen || state.session.Current().Text() != source {
					t.Fatal("table menu did not open without changing the document")
				}
			})
		}
	}
}

func TestOutlinePeekDoesNotCompeteWithHeadingTooltip(t *testing.T) {
	for _, language := range []string{"zh-CN", "zh-TW", "en", "ja", "ko"} {
		t.Run(language, func(t *testing.T) {
			state, driver := testDriver(t)
			state.preferences.Language = language
			state.session.Current().Replace("# Chapter\n\n" + strings.Repeat("长段落 Mixed text and words ", 12) + "\n\n## Subtitle\n\nContent\n")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, outlineToggleID)
			row := outlineRowBounds(t, driver, 0)
			if err := driver.Move(row.X+8, row.Y+10); err != nil {
				t.Fatal(err)
			}
			if err := driver.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			frame := driver.Snapshot()
			heading := tableControlHit(t, frame.Hits, outlineRows.At(0))
			if heading.Hint == "" {
				t.Fatal("missing accessibility hint")
			}
			preview := false
			for _, label := range frame.Texts {
				if label.Layer == layerTooltip {
					t.Fatalf("extra tooltip obscures section preview: %q", label.Value)
				}
				if label.Layer == layerInlinePopover && label.Value == "Chapter" {
					preview = true
				}
			}
			if !preview {
				t.Fatal("missing chapter preview")
			}
			sidebar := tableControlHit(t, frame.Hits, sidebarResizeID)
			if err := driver.Move(sidebar.Bounds.X+2, sidebar.Bounds.Y+10); err != nil {
				t.Fatal(err)
			}
			if err := driver.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if state.chrome.tooltip.Showing() != sidebar.ID {
				t.Fatal("leaving the preview did not restore other tooltips")
			}
		})
	}
}
