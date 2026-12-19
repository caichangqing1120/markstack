package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"markstack/internal/aiclient"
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

func (change repairChange) actions() []string {
	switch change.issue.Kind {
	case "diagram-text":
		if change.mode == "sequence-pages" {
			return []string{"sequence-pages", "sequence-landscape"}
		}
		if change.mode == "fit-diagram" {
			return []string{"fit-diagram", "wide-sheet"}
		}
	case "wide-code":
		return []string{"wrap72", "wrap88", "wrap96"}
	case "orphan-line":
		if change.mode == "balance" {
			return []string{"balance", "next"}
		}
	}
	return []string{change.mode}
}

func (review *publicationRepair) requestPlan(s *model, p *publicationPanel) {
	cfg := s.ai.config.Normalize()
	cfg.SystemPrompt = ""
	target := p.options.Target
	review.provider = s.aiCtrl().activeAIProviderTitle()
	changes := slices.Clone(review.changes)
	lengths := make(map[int]int)
	for _, issue := range p.result.issues {
		if issue.Kind == "wide-code" && !issue.Generated && issue.Start >= 0 && issue.Start < issue.End && issue.End <= len(p.request.source) {
			line := p.request.source[issue.Start:issue.End]
			lengths[issue.Block] = max(lengths[issue.Block], issue.LongestLine, utf8.RuneCountInString(line))
		}
	}
	items := make([]repairPromptItem, len(changes))
	for i, change := range changes {
		item := repairPromptItem{ID: i + 1, Kind: change.issue.Kind, Count: change.count, Page: change.issue.Page, Actions: change.actions()}
		switch item.Kind {
		case "wide-table":
			item.Columns = p.result.proof.Tables[change.issue.Block].Columns
		case "diagram-text":
			item.DiagramPt = change.issue.DiagramPt
			if item.Page > 0 && item.Page <= len(p.result.proof.Pages) {
				for _, op := range p.result.proof.Pages[item.Page-1] {
					if op.Block == change.issue.Block && op.Scene != nil {
						item.DiagramWidth, item.DiagramHeight = int(op.Scene.Width), int(op.Scene.Height)
						break
					}
				}
			}
		case "wide-code":
			item.LongestLine = lengths[change.issue.Block]
		case "orphan-line":
			item.LinesOnPage = proofBlockLines(&p.result, change.issue.Block, item.Page-1)
			item.LinesOnNext = proofBlockLines(&p.result, change.issue.Block, item.Page)
		case "glyph":
			item.Codepoint = fmt.Sprintf("U+%04X", change.issue.Number)
		}
		items[i] = item
	}
	review.plan.start(s.invalidator.Invalidate, func(ctx context.Context) ([]repairChange, error) {
		input, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}
		req := aiclient.ChatRequest{
			SystemPrompt: `Choose a conservative publication layout plan. Reply only with a JSON array of objects {"id":1,"action":"..."}. Return each id exactly once, using one of its allowed actions or "skip" if unsafe. wrap72, wrap88 and wrap96 are soft code column limits. compact-flow tries a vertical layout for a flowchart with text below 8 points. sequence-pages automatically paginates a sequence at message boundaries with repeated headers. sequence-landscape uses wider pages for the same split. Compare diagramWidth and diagramHeight in scene units, prefer automatic unless the diagram is much wider than tall. fit-diagram enlarges a vector within the available space and can select landscape. wide-sheet and wide-table try landscape for a single diagram or table. Prefer readable balanced lines and avoid unnecessary page breaks. balance keeps pairs of lines together, next moves the block to a fresh page, label spells out a keyboard symbol and dedupe removes the repeated punctuation mark. Do not output source text, explanations, or tools.`,
			Prompt:       string(target) + "\n" + string(input), MaxTokens: min(8192, 512+len(items)*24),
		}
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		var answer strings.Builder
		err = aiclient.StreamChat(ctx, cfg, req, func(delta string) {
			if answer.Len()+len(delta) > 64<<10 {
				cancel()
				return
			}
			answer.WriteString(delta)
		})
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return decodeRepairPlan(answer.String(), changes)
	})
}

var errRepairPlan = errors.New("invalid publication repair plan")

func decodeRepairPlan(answer string, changes []repairChange) ([]repairChange, error) {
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
			result[i].selected = false
			continue
		}
		if !slices.Contains(result[i].actions(), choice.Action) {
			return nil, errRepairPlan
		}
		// Landscape is an orientation override. Retain the cloned layout
		// mode so a sequence still splits at message boundaries.
		if choice.Action == "sequence-landscape" || choice.Action == "wide-sheet" {
			result[i].orientation = exportpdf.DiagramLandscape
		} else {
			result[i].mode = choice.Action
		}
	}
	return result, nil
}
