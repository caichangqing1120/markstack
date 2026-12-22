package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/publication"
)

func (review *publicationRepair) requestPlan(s *model, p *publicationPanel) {
	cfg := s.ai.config.Normalize()
	cfg.SystemPrompt = ""
	target := p.options.Target
	review.provider = s.aiCtrl().activeAIProviderTitle()
	changes := slices.Clone(review.changes)
	items := p.result.RepairMeasurements(p.request.Source, changes)
	review.plan.start(s.invalidator.Invalidate, func(ctx context.Context) ([]publication.RepairChange, error) {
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
		return publication.DecodeRepairPlan(answer.String(), changes)
	})
}
