package publication

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"markstack/internal/exportpdf"
)

// Only these bounded measurements and allowed actions cross the AI boundary.
// Never serialize a publicationRequest, source, attachment or editor context.
type repairPromptItem struct {
	ID            int      `json:"id"`
	Kind          string   `json:"kind"`
	Count         int      `json:"count"`
	Page          int      `json:"page,omitempty"`
	LongestLine   int      `json:"longestLine,omitempty"`
	LinesOnPage   int      `json:"linesOnPage,omitempty"`
	LinesOnNext   int      `json:"linesOnNextPage,omitempty"`
	Codepoint     string   `json:"codepoint,omitempty"`
	DiagramPt     float64  `json:"diagramPt,omitempty"`
	DiagramWidth  int      `json:"diagramWidth,omitempty"`
	DiagramHeight int      `json:"diagramHeight,omitempty"`
	Columns       int      `json:"columns,omitempty"`
	Actions       []string `json:"actions"`
}

func (change RepairChange) actions() []string {
	switch change.Issue.Kind {
	case "diagram-text":
		if change.Mode == "sequence-pages" {
			return []string{"sequence-pages", "sequence-landscape"}
		}
		if change.Mode == "fit-diagram" {
			return []string{"fit-diagram", "wide-sheet"}
		}
	case "wide-code":
		return []string{"wrap72", "wrap88", "wrap96"}
	case "orphan-line":
		if change.Mode == "balance" {
			return []string{"balance", "next"}
		}
	}
	return []string{change.Mode}
}

var errRepairPlan = errors.New("invalid publication repair plan")

func DecodeRepairPlan(answer string, changes []RepairChange) ([]RepairChange, error) {
	answer = strings.TrimSpace(answer)
	if strings.HasPrefix(answer, "\x60\x60\x60json") && strings.HasSuffix(answer, "\x60\x60\x60") {
		answer = strings.TrimSuffix(strings.TrimPrefix(answer, "\x60\x60\x60json"), "\x60\x60\x60")
	}
	var decisions []struct {
		ID     int    `json:"id"`
		Action string `json:"action"`
	}
	decoder := json.NewDecoder(strings.NewReader(answer))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&decisions) != nil || decoder.Decode(new(any)) != io.EOF || len(decisions) != len(changes) {
		return nil, errRepairPlan
	}
	result := slices.Clone(changes)
	seen := make([]bool, len(result))
	for _, choice := range decisions {
		i := choice.ID - 1
		if i < 0 || i >= len(result) || seen[i] {
			return nil, errRepairPlan
		}
		seen[i] = true
		if choice.Action == "skip" {
			result[i].Selected = false
			continue
		}
		if !slices.Contains(result[i].actions(), choice.Action) {
			return nil, errRepairPlan
		}
		// Landscape is an orientation override. Retain the cloned layout
		// mode so a sequence still splits at message boundaries.
		if choice.Action == "sequence-landscape" || choice.Action == "wide-sheet" {
			result[i].Orientation = exportpdf.DiagramLandscape
		} else {
			result[i].Mode = choice.Action
		}
	}
	return result, nil
}

// RepairMeasurements allows layout facts and permitted actions only. Keep
// the source, attachment paths, titles and document identity in this process.
func (out *Result) RepairMeasurements(source string, changes []RepairChange) []repairPromptItem {
	lengths := make(map[int]int)
	for _, issue := range out.Issues {
		if issue.Kind == "wide-code" && !issue.Generated && issue.Start >= 0 && issue.Start < issue.End && issue.End <= len(source) {
			line := source[issue.Start:issue.End]
			lengths[issue.Block] = max(lengths[issue.Block], issue.LongestLine, utf8.RuneCountInString(line))
		}
	}
	items := make([]repairPromptItem, len(changes))
	for i, change := range changes {
		item := repairPromptItem{ID: i + 1, Kind: change.Issue.Kind, Count: change.Count, Page: change.Issue.Page, Actions: change.actions()}
		switch item.Kind {
		case "wide-table":
			item.Columns = out.Proof.Tables[change.Issue.Block].Columns
		case "diagram-text":
			item.DiagramPt = change.Issue.DiagramPt
			if item.Page > 0 && item.Page <= len(out.Proof.Pages) {
				for _, op := range out.Proof.Pages[item.Page-1] {
					if op.Block == change.Issue.Block && op.Scene != nil {
						item.DiagramWidth, item.DiagramHeight = int(op.Scene.Width), int(op.Scene.Height)
						break
					}
				}
			}
		case "wide-code":
			item.LongestLine = lengths[change.Issue.Block]
		case "orphan-line":
			item.LinesOnPage = out.BlockLines(change.Issue.Block, item.Page-1)
			item.LinesOnNext = out.BlockLines(change.Issue.Block, item.Page)
		case "glyph":
			item.Codepoint = fmt.Sprintf("U+%04X", change.Issue.Number)
		}
		items[i] = item
	}
	return items
}
