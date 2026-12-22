package publication

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"markstack/internal/exportpdf"
	"markstack/internal/workspace"
)

func TestRepairOptionsAndPlanKeepOriginalAndExcludeManuscriptText(t *testing.T) {
	const src = "机密标题\n\n，，"
	issue := Issue{Kind: "punctuation", Start: len(src) - 6, End: len(src), Replacement: "，"}
	proof := Result{}
	proof.Issues = []Issue{issue}
	opts := proof.RepairChoices(src, true, nil)
	if len(opts) != 1 || opts[0].Mode != "dedupe" || !opts[0].Selected || len(proof.RepairChoices(src, false, nil)) != 0 || len(proof.RepairChoices("short", true, nil)) != 0 {
		t.Fatalf("unsafe choices %+v", opts)
	}
	opts[0].Title = src
	items := proof.RepairMeasurements(src, opts)
	body, err := json.Marshal(items)
	if err != nil || strings.Contains(string(body), "机密") || strings.Contains(string(body), "，") || !strings.Contains(string(body), "dedupe") {
		t.Fatalf("bad payload %s / %v", body, err)
	}
	for _, text := range []string{`[{"id":1,"action":"replace"}]`, `[{"id":1,"action":"skip","text":"replace"}]`, `[{"id":1,"action":"skip"}] true`, `[]`} {
		if _, err := DecodeRepairPlan(text, opts); err == nil {
			t.Fatalf("accepted %s", text)
		}
	}
	selected, err := DecodeRepairPlan(`[{"id":1,"action":"skip"}]`, opts)
	if err != nil || selected[0].Selected || !opts[0].Selected {
		t.Fatal("mutated choices", err)
	}
}

func TestRepairTrialHonorsProvenanceAndCancellation(t *testing.T) {
	src := "，，"
	b := Build{Source: src, Original: "changed", Repairs: exportpdf.Repairs{Blocks: map[int]exportpdf.BlockRepair{1: {Balance: true}}}}
	fix := RepairChange{Selected: true, Mode: "dedupe", Issue: Issue{Kind: "punctuation", Start: 0, End: len(src), Replacement: "，"}}
	if _, err := b.RenderRepairTrial(t.Context(), []RepairChange{fix}); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("outdated snapshot accepted %v", err)
	}
	b.Original = b.Source
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	wrap := RepairChange{Selected: true, Mode: "wrap72", Issue: Issue{Kind: "wide-code", Block: 1}}
	if _, err := b.RenderRepairTrial(ctx, []RepairChange{fix, wrap}); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation %v", err)
	}
	if b.Repairs.Blocks[1].CodeColumns != 0 || !b.Repairs.Blocks[1].Balance || b.Source != src {
		t.Fatal("mutated original")
	}
}
