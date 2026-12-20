package main

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func liveRevealBenchmarkSource() string {
	var builder strings.Builder
	builder.WriteString("$E=mc^2$ 与 [text](https://example.com/old) 结束\n\n")
	paragraph := "填充段落中文内容 with Latin words and 数字 1234567890 的重复内容。\n\n"
	for builder.Len() < 200<<10 {
		builder.WriteString(paragraph)
	}
	return builder.String()
}

func BenchmarkLiveInlineRevealKeystroke(b *testing.B) {
	stateDir := b.TempDir()
	for _, name := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT", "AI_CONFIG"} {
		b.Setenv("MARKSTACK_"+name+"_PATH", filepath.Join(stateDir, strings.ToLower(name)+".json"))
	}
	source := liveRevealBenchmarkSource()
	setup := func(b *testing.B) (*model, *app.Driver) {
		state := newModel()
		b.Cleanup(state.shutdownBackground)
		state.session.Current().ResetCleanContent("live-bench.md", source)
		state.mode = renderedMode
		var canvas gfx.Canvas
		driver, err := app.NewDriver(newConfig(state), &canvas)
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(driver.Close)
		if err := driver.Resize(1000, 720); err != nil {
			b.Fatal(err)
		}
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == renderedRows.At(0) {
				if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					b.Fatal(err)
				}
				break
			}
		}
		if !state.rich.active {
			b.Fatal("paragraph did not activate")
		}
		return state, driver
	}
	visibleRune := func(state *model, needle string, offset int) int {
		index := strings.Index(state.rich.block.Visible, needle)
		if index < 0 {
			b.Fatalf("visible text lacks %q: %q", needle, state.rich.block.Visible)
		}
		return utf8.RuneCountInString(state.rich.block.Visible[:index]) + offset
	}
	enterLinkLive := func(state *model) {
		if result := state.onKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt}); !result.Handled {
			b.Fatal("Alt+Enter did not enter live link draft")
		}
	}
	replaceDraft := func(state *model, driver *app.Driver, raw string) {
		draft := state.rich.revealState.live
		if draft == nil {
			b.Fatal("live draft not active")
		}
		value := state.rich.input.String()
		start := utf8.RuneCountInString(value[:draft.viewPrefix])
		end := utf8.RuneCountInString(value[:len(value)-draft.viewSuffix])
		if err := driver.SelectText(start, end); err != nil {
			b.Fatal(err)
		}
		if err := driver.Type(raw); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("math-typing", func(b *testing.B) {
		state, driver := setup(b)
		pos := visibleRune(state, "E=mc", 1)
		if err := driver.SelectText(pos, pos); err != nil {
			b.Fatal(err)
		}
		if state.rich.revealState.live == nil {
			b.Fatal("caret in math did not enter live draft")
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if i%2 == 0 {
				if err := driver.Type("x"); err != nil {
					b.Fatal(err)
				}
			} else if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				b.Fatal(err)
			}
		}
		if state.session.Current().Text() != source || state.rich.revealState.live == nil {
			b.Fatal("math draft typing mutated the document or exited")
		}
	})
	b.Run("math-commit", func(b *testing.B) {
		state, driver := setup(b)
		pos := visibleRune(state, "E=mc", 1)
		variants := [2]string{"$E=mc^2$", "$E=mc^3$"}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			if err := driver.SelectText(pos, pos); err != nil {
				b.Fatal(err)
			}
			replaceDraft(state, driver, variants[(i+1)%2])
			b.StartTimer()
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				b.Fatal(err)
			}
			if state.rich.revealState.live != nil {
				b.Fatal("commit did not exit live draft")
			}
		}
	})
	b.Run("link-typing", func(b *testing.B) {
		state, driver := setup(b)
		pos := visibleRune(state, "text", 1)
		if err := driver.SelectText(pos, pos); err != nil {
			b.Fatal(err)
		}
		enterLinkLive(state)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if i%2 == 0 {
				if err := driver.Type("x"); err != nil {
					b.Fatal(err)
				}
			} else if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				b.Fatal(err)
			}
		}
		if state.session.Current().Text() != source || state.rich.revealState.live == nil {
			b.Fatal("link draft typing mutated the document or exited")
		}
	})
	b.Run("link-commit", func(b *testing.B) {
		state, driver := setup(b)
		pos := visibleRune(state, "text", 1)
		variants := [2]string{"[text](https://example.com/old)", "[text](https://example.com/new)"}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			if err := driver.SelectText(pos, pos); err != nil {
				b.Fatal(err)
			}
			enterLinkLive(state)
			replaceDraft(state, driver, variants[(i+1)%2])
			b.StartTimer()
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				b.Fatal(err)
			}
			if state.rich.revealState.live != nil {
				b.Fatal("commit did not exit live draft")
			}
		}
	})
}
