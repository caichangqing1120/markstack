package diagramrender

import (
	"math"
	"testing"

	"markstack/internal/vectorrender"
)

func TestSubgraphEdgesMeetFramesAndCenterLabels(t *testing.T) {
	for _, direction := range []string{"TD", "BT", "LR", "RL"} {
		t.Run(direction, func(t *testing.T) {
			const body = "\nsubgraph Front[前端页面]\nA[输入] --> B[提交]\nend\nsubgraph Back[后端服务]\nC[接收] --> D[处理]\nend\n"
			layout := func(connection string) vectorrender.Scene {
				t.Helper()
				scene, err := Layout("flowchart "+direction+body+connection, nil)
				if err != nil {
					t.Fatal(err)
				}
				return scene
			}
			scene := layout("Front -->|传输| Back")
			var groups []vectorrender.Op
			var start, tip, label point
			for _, op := range scene.Ops {
				switch {
				case op.Group:
					groups = append(groups, op)
				case op.Kind == vectorrender.Line:
					start = op.Points[0]
				case op.Kind == vectorrender.Polygon:
					tip = op.Points[0]
				case op.Kind == vectorrender.Text && op.Text == "传输":
					label = point{X: op.At.X + op.Width/2, Y: op.At.Y - op.Size*.33}
				}
			}
			if len(groups) != 2 {
				t.Fatalf("got %d groups", len(groups))
			}
			a, b := groups[0], groups[1]
			from, to := center(a), center(b)
			switch direction {
			case "TD":
				from.Y, to.Y = a.At.Y+a.Height, b.At.Y
			case "BT":
				from.Y, to.Y = a.At.Y, b.At.Y+b.Height
			case "LR":
				from.X, to.X = a.At.X+a.Width, b.At.X
			case "RL":
				from.X, to.X = a.At.X, b.At.X+b.Width
			}
			if start != from || tip != to || math.Abs(label.X-(from.X+to.X)/2) > .01 || math.Abs(label.Y-(from.Y+to.Y)/2) > .01 {
				t.Fatalf("got %+v -> %+v, label %+v, want frames %+v -> %+v", start, tip, label, from, to)
			}
			if layout("B -->|传输| C").SVG("nodes", false) == scene.SVG("nodes", false) {
				t.Fatal("direct node edges were promoted to group edges")
			}
		})
	}
}
