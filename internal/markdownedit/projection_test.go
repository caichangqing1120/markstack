package markdownedit

import (
	"reflect"
	"strings"
	"testing"
)

func TestProjectionMatchesIndependentParses(t *testing.T) {
	inputs := []string{
		"", "plain paragraph\n", "# 中文 **strong *nested*** [x](other.md)\n",
		"---\ncaption: '[header](other.md)'\n---\n\n> [!NOTE]\n> [inside](other.md)\n",
		"\ufeff---\r\ntitle: header\r\n---\r\n\r\n> [!TIP] 标题\r\n> ==body== $x$\r\n\r\n$$\r\nx^2\r\n$$\r\n",
		"==hi== ~sub~ ^sup^ <u>under</u> $x$ ![==alt==](x.png)\n",
		"- [ ] **task**\n  - [label](other.md)\n\n> quote *text*\n",
		"| **h** | $x$ |\n| --- | --- |\n| `a` | ==b== |\n",
		"[ref]: other.md\n\n[full][ref] [ref][] [ref] ![alt](x.png) ` raw `\n",
		"<!-- **hidden** -->\n\n```md\n==raw==\n```\n\n$$single$$\n",
		string([]byte{'$', 'x', '$', ' ', 0xff, '\n'}),
	}
	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			data := []byte(input)
			got := ParseProjection(data)
			if want := Parse(data); !reflect.DeepEqual(got.Blocks, want) {
				t.Fatalf("editing blocks changed: got=%+v want=%+v", got.Blocks, want)
			}
			if want := ParseInlines(data); !reflect.DeepEqual(got.Inlines, want) {
				t.Fatalf("inline ranges changed: got=%+v want=%+v", got.Inlines, want)
			}
			want := projectionTechnicalFromAST(data)
			if len(got.Technical) != len(want) {
				t.Fatalf("technical count changed: got=%+v want=%+v", got.Technical, want)
			}
			for i, span := range got.Technical {
				other := want[i]
				// Display embeds AST parent/sibling pointers; only its source
				// metadata is consumed by the projection, never tree identity.
				if (span.Display == nil) != (other.Display == nil) {
					t.Fatal("display classification changed")
				}
				if span.Display != nil {
					a, b := span.Display, other.Display
					if a.Start != b.Start || a.End != b.End || a.BodyStart != b.BodyStart || a.BodyEnd != b.BodyEnd || a.SingleLine != b.SingleLine {
						t.Fatal("display body range changed")
					}
					span.Display, other.Display = nil, nil
				}
				if span != other {
					t.Fatalf("technical range changed: got=%+v want=%+v", span, other)
				}
			}
		})
	}
}

func TestProjectionCardOwnsTechnicalChildren(t *testing.T) {
	input := "---\ncaption: '[header](other.md)'\n---\n\n> [!NOTE] Title\n> ==body== $x$ [inside](other.md)\n\n$$\ny^2\n$$\n"
	got := ParseProjection([]byte(input))
	if len(got.Technical) != 3 || got.Technical[0].Card != FrontMatter || got.Technical[1].Card != Callout || got.Technical[2].Display == nil {
		t.Fatalf("card children escaped into outer projection: %+v", got.Technical)
	}
	var links int
	for _, in := range got.Inlines {
		if in.Kind == "link" {
			links++
			if input[in.Content.Start:in.Content.End] != "inside" {
				t.Fatal("FrontMatter must remain opaque to editing inlines")
			}
		}
	}
	if links != 1 || !strings.Contains(got.Technical[1].Text, "$x$") {
		t.Fatal("callout body metadata lost")
	}
}

// Compare the combined inline/projection traversal with the ordinary AST walk.
func projectionTechnicalFromAST(data []byte) []TechnicalSpan {
	reader, metadata, hasMetadata := projectionReader(data)
	collector := technicalCollector{source: data}
	if hasMetadata {
		collector.metadata(metadata)
	}
	collector.walk(parser.Parser().Parse(reader))
	return collector.ranges
}
