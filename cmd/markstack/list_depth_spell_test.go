//go:build vivahead

package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/spell"
)

// The position cache must move with the text even when its byte content,
// document ID, block number, width and height are unchanged.
func TestListDeepTabSpellGeometry(t *testing.T) {
	for _, marker := range []string{"1. ", "- "} {
		t.Run(strings.TrimSpace(marker), func(t *testing.T) {
			s, hs, d, _ := openV05HeadlessSession(t, 1050, 783)
			defer s.shutdownBackground()
			s.preferences.OrderedListStyle = "ordered-alpha"
			s.preferences.UnorderedListStyle = "star"
			s.panes.Sidebar = false
			s.aux.setSpellChecker(s, spell.NewMockChecker(map[string]bool{}, nil))
			doc := s.session.Current()
			words := []string{"ewqeqw", "eqwe", "qweq"}
			var source strings.Builder
			for i, v := range append([]string{"1", "2", "3", "4", "1"}, words...) {
				source.WriteString(strings.Repeat(" ", len(marker)*min(i, 4)) + marker + v + "\n")
			}
			const tail = "\n## 语法高亮代码块\n"
			doc.Replace(source.String() + tail)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(d.Paint())
			clickID(t, d, renderedModeID)
			verify := func(stage string) {
				t.Helper()
				runtime := s.aux.ensureRuntime()
				runtime.SetSpellDrawCount(0)
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					s.invalidator.Invalidate()
					must(d.Pump())
					must(hs.Rest())
					if runtime.SpellDrawCount() >= len(words) {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				if runtime.SpellDrawCount() != len(words) {
					t.Fatalf("%s: missing underlines: %d", stage, runtime.SpellDrawCount())
				}
				snapshot := d.Snapshot()
				for _, word := range words {
					var text gfx.Rect
					for _, label := range snapshot.Texts {
						if label.Value == word {
							text = label.Bounds
							break
						}
					}
					if text.Width == 0 {
						t.Fatalf("%s: missing text %s", stage, word)
					}
					x := float32(math.MaxFloat32)
					for _, rect := range snapshot.Primitives {
						if rect.Color == spellWaveColorLight && rect.Bounds.Y >= text.Y+text.Height-5 && rect.Bounds.Y <= text.Y+text.Height {
							x = min(x, rect.Bounds.X)
						}
					}
					if math.Abs(float64(text.X-x)) > 1 {
						t.Errorf("%s: %s starts at %.1f, underline starts at %.1f", stage, word, text.X, x)
					}
				}
			}
			verify("before")
			for i := 5; i <= 7; i++ {
				clickID(t, d, renderedRows.At(i))
				for n := 4; n < i; n++ {
					must(d.Key(gfx.KeyTab, 0))
					if got := s.parsed.Blocks[i].Level; got != n+1 {
						t.Fatalf("row %d at depth %d, want %d", i, got, n+1)
					}
				}
			}
			must(d.Key(gfx.KeyEnter, 0))
			verify("after consecutive tabs")
			for i := 0; i < 7; i++ {
				must(d.Key(gfx.KeyTab, gfx.ModifierShift))
			}
			if s.rich.index != 8 || s.parsed.Blocks[8].Level != 0 || !strings.HasSuffix(doc.Text(), tail) {
				t.Fatalf("unexpected end: %q", doc.Text())
			}
			verify("after outdenting last item")
		})
	}
}
