package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestProjectionPreservesFrontMatterSourceLinks(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n"} {
		for _, bom := range []string{"", "\ufeff"} {
			input := bom + strings.ReplaceAll("---\ncaption: '[header](other.md)'\n---\n\n> [!NOTE]\n> [inside](other.md)\n", "\n", newline)
			var state model
			blocks := state.parseMarkdownProjectionWithBlocks(input)
			state.localLinks.Update(input)
			markdownview.ProjectLinks(&state.localLinks, &state.parsed)
			if len(blocks) != 2 || blocks[0].Kind != markdownedit.FrontMatter || blocks[1].Kind != markdownedit.Callout {
				t.Fatalf("card blocks changed: %+v", blocks)
			}
			for _, label := range []string{"header", "inside"} {
				at := strings.Index(input, label)
				if state.localLinks.At(at) != "other.md" {
					t.Fatalf("source link %s lost: %+v", label, state.localLinks.Links)
				}
			}
			inlines := state.preview.parseInlines(input)
			if len(inlines) != 1 || input[inlines[0].Content.Start:inlines[0].Content.End] != "inside" {
				t.Fatalf("editing inline boundaries changed: %+v", inlines)
			}
		}
	}
}

func TestProjectionFormulaPointersFollowVivaRevision(t *testing.T) {
	var state model
	for _, input := range []string{
		"==first $x$==\n\n$$\ny^2\n$$\n\n> [!NOTE]\n> $card$\n",
		strings.Repeat("plain *text* and $z$.\n\n", 40),
		"plain text\n",
		"> [!TIP]\n> ==inside== $body$\n\n$$single$$\n\n==last== $a$\n",
		"",
	} {
		got := state.parseMarkdownProjectionWithBlocks(input)
		if !reflect.DeepEqual(got, markdownedit.Parse([]byte(input))) || !reflect.DeepEqual(state.preview.parseInlines(input), markdownedit.ParseInlines([]byte(input))) {
			t.Fatal("source metadata retained from a previous revision")
		}
		if strings.Contains(input, "$") != (len(state.preview.formulas) > 0) || strings.Contains(input, "$$") != (len(state.preview.displayMath) == 1) {
			t.Fatal("formula metadata was lost or retained from a previous revision")
		}
		owned := map[*markdown.Span]bool{}
		for i := range state.parsed.Blocks {
			block := &state.parsed.Blocks[i]
			spans := state.parsed.Spans(block)
			for j := range spans {
				owned[&spans[j]] = true
			}
			for _, cell := range state.parsed.Cells(block) {
				spans := state.parsed.CellSpans(cell)
				for j := range spans {
					owned[&spans[j]] = true
				}
			}
		}
		for span := range state.preview.formulas {
			if !owned[span] {
				t.Fatal("formula pointer outlived Viva's current span storage")
			}
		}
		for i := range state.preview.displayMath {
			if i < 0 || i >= len(state.parsed.Blocks) || state.parsed.Blocks[i].Kind != markdown.Code || state.parsed.Blocks[i].Info != "LaTeX" {
				t.Fatal("display placeholder outlived its code block")
			}
		}
	}
}

func TestProjectionPreservesRawGFMLinksInTechnicalSyntax(t *testing.T) {
	for _, input := range []string{
		"$[label](other.md)$\n",
		"$$\n[label](other.md)\n$$\n",
		"> [!NOTE] [label](other.md)\n> body\n",
	} {
		var state model
		state.parseMarkdownProjectionWithBlocks(input)
		state.localLinks.Update(input)
		if state.localLinks.At(strings.Index(input, "label")) != "other.md" {
			t.Fatalf("raw GFM source link was hidden by technical syntax: %q", input)
		}
		for _, in := range state.preview.parseInlines(input) {
			if in.Kind == "link" {
				t.Fatalf("technical AST unexpectedly exposes the raw GFM link: %q", input)
			}
		}
	}
}
