package main

import (
	"fmt"
	"strconv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var writingGoalChipIDs = controlTree.Sub(page, controlTree.Name("writing-goal-chips"))

var writingGoalPresets = [...]int{0, 500, 1000, 2000, 5000}

func writingGoalProgress(words, goal int) float32 {
	if goal <= 0 || words <= 0 {
		return 0
	}
	if words >= goal {
		return 1
	}
	return float32(words) / float32(goal)
}

func (state *model) paintWritingGoalSection(canvas *gfx.Canvas, palette colors, bounds ui.Rect, wordCount int) {
	goal := state.preferences.WritingGoalWords
	local := state.local
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: 1}, palette.border)
	title := local("写作目标", "Writing Goal")
	if goal > 0 {
		pct := int(writingGoalProgress(wordCount, goal) * 100)
		title = fmt.Sprintf(local("写作目标 %d / %d (%d%%)", "Goal %d / %d (%d%%)"), wordCount, goal, pct)
	}
	canvas.Label(title, ui.Rect{X: bounds.X, Y: bounds.Y + 6, Width: bounds.Width, Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.inkSecondary})

	barY := bounds.Y + 26
	if goal > 0 {
		track := ui.Rect{X: bounds.X, Y: barY, Width: bounds.Width, Height: 5}
		canvas.Rounded(track, 2.5, palette.well)
		fillW := track.Width * writingGoalProgress(wordCount, goal)
		if fillW > 0 {
			barColor := palette.accent
			if wordCount >= goal {
				barColor = ui.RGB(34, 154, 86)
			}
			canvas.Rounded(ui.Rect{X: track.X, Y: track.Y, Width: max(5, fillW), Height: track.Height}, 2.5, barColor)
		}
		barY += 10
	} else {
		barY += 4
	}

	chipW := (bounds.Width - float32(len(writingGoalPresets)-1)*4) / float32(len(writingGoalPresets))
	for i, preset := range writingGoalPresets {
		caption := strconv.Itoa(preset)
		if preset == 0 {
			caption = local("关闭", "Off")
		}
		chipRect := ui.Rect{X: bounds.X + float32(i)*(chipW+4), Y: barY, Width: chipW, Height: 22}
		id := writingGoalChipIDs.At(i)
		active := goal == preset
		p := preset
		paintAIButton(canvas, palette, id, caption, chipRect, active, func() {
			prefs := state.preferences
			prefs.WritingGoalWords = p
			state.changeSettings(prefs)
		})
	}
}
