package exporthtml

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
	"markstack/internal/markdownsyntax"

	"markstack/internal/diagramrender"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

type Vector struct {
	Scene    vectorrender.Scene
	Label    string
	Inline   bool
	Body     string
	Math     bool
	Deferred bool
}

type vectorNode struct {
	ast.BaseInline
	index int
}

var kindVector = ast.NewNodeKind("MarkStackVector")

func (*vectorNode) Kind() ast.NodeKind                 { return kindVector }
func (node *vectorNode) Dump(source []byte, level int) { ast.DumpHelper(node, source, level, nil, nil) }

type documentRenderer struct{}

func (documentRenderer) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(kindPDFContents, renderPDFContents)
	registerSafeDetailsRenderer(register)
	register.Register(kindVector, func(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		_, err := fmt.Fprintf(writer, `<markstack-vector data-index="%d"></markstack-vector>`, node.(*vectorNode).index)
		return ast.WalkSkipChildren, err
	})
}

var markdownParser = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote, mathrender.Markdown{}, markdownsyntax.Markdown{}),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(documentRenderer{}, 100))))

func collectVectors(root ast.Node, source []byte, limit int) ([]Vector, error) {
	return collectVectorsMode(root, source, limit, true)
}

func collectVectorsMode(root ast.Node, source []byte, limit int, layoutVectors bool) ([]Vector, error) {
	var vectors []Vector
	remaining := limit
	var visit func(ast.Node, bool) error
	visit = func(parent ast.Node, alt bool) error {
		for node := parent.FirstChild(); node != nil; {
			next := node.NextSibling()
			var vector Vector
			var err error
			switch typed := node.(type) {
			case *mathrender.Inline:
				if alt {
					parent.ReplaceChild(parent, node, ast.NewString(typed.Range.Value(source)))
					node = next
					continue
				}
				vector = Vector{Label: string(typed.Range.Value(source)), Inline: true, Body: typed.Body(source), Math: true, Deferred: !layoutVectors}
				if layoutVectors {
					vector.Scene, _ = mathrender.Layout(vector.Body, 16, nil)
				}
			case *mathrender.Display:
				vector = Vector{Label: string(source[typed.Start:typed.End]), Body: typed.Body(source), Math: true, Deferred: !layoutVectors}
				if layoutVectors {
					vector.Scene, _ = mathrender.Layout(vector.Body, 21, nil)
				}
			case *ast.FencedCodeBlock:
				if strings.EqualFold(string(typed.Language(source)), "mermaid") {
					body := string(typed.Lines().Value(source))
					if layoutVectors {
						vector.Body = body
						vector.Scene, err = diagramrender.Layout(vector.Body, nil)
						if err == nil {
							vector.Label = "Mermaid 图表"
						}
					} else if looksLikeMermaidDiagram(body) {
						vector = Vector{Label: "Mermaid 图表", Body: body, Deferred: true}
					}
				}
			}
			if vector.Label != "" {
				remaining -= len(vector.Scene.Ops)*128 + len(vector.Label) + len(vector.Body) + 128
				for _, op := range vector.Scene.Ops {
					remaining -= len(op.Points)*16 + len(op.Text) + len(op.Fill)
				}
				if remaining < 0 {
					return ErrTooLarge
				}
				parent.ReplaceChild(parent, node, &vectorNode{index: len(vectors)})
				vectors = append(vectors, vector)
			} else if err := visit(node, alt || node.Kind() == ast.KindImage); err != nil {
				return err
			}
			node = next
		}
		return nil
	}
	if err := visit(root, false); err != nil {
		return nil, err
	}
	return vectors, nil
}

// looksLikeMermaidDiagram performs a cheap syntactic pre-check mirroring
// diagramrender.Layout's supported headers and bounds without laying out a
// scene, so obviously invalid Mermaid blocks remain ordinary code blocks.
func looksLikeMermaidDiagram(source string) bool {
	if len(source) > 65536 || !utf8.ValidString(source) {
		return false
	}
	var first string
	nonComment := 0
	for line := range strings.SplitSeq(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") {
			continue
		}
		if nonComment == 0 {
			first = trimmed
		}
		nonComment++
		if nonComment > 513 {
			return false
		}
	}
	if nonComment < 2 {
		return false
	}
	if first == "sequenceDiagram" {
		return true
	}
	firstLine := strings.TrimSpace(strings.TrimSuffix(first, ";"))
	switch {
	case firstLine == "stateDiagram" || firstLine == "stateDiagram-v2",
		firstLine == "classDiagram",
		firstLine == "erDiagram",
		firstLine == "pie" || strings.HasPrefix(firstLine, "pie "),
		firstLine == "mindmap",
		firstLine == "gantt",
		firstLine == "timeline",
		firstLine == "journey",
		firstLine == "quadrantChart",
		firstLine == "gitGraph" || strings.HasPrefix(firstLine, "gitGraph "),
		firstLine == "xychart-beta" || firstLine == "xychart" ||
			strings.HasPrefix(firstLine, "xychart-beta ") || strings.HasPrefix(firstLine, "xychart "):
		return true
	}
	header := strings.Fields(firstLine)
	if len(header) != 2 || (header[0] != "flowchart" && header[0] != "graph") {
		return false
	}
	switch strings.ToUpper(header[1]) {
	case "TD", "TB", "BT", "LR", "RL":
		return true
	default:
		return false
	}
}
