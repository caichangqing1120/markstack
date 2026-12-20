package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/session"
)

var (
	writingGoalChipIDs     = controlTree.Sub(page, controlTree.Name("writing-goal-chips"))
	writingGoalModeTotalID = controlTree.ID(page, "writing-goal-mode-total")
	writingGoalModeDailyID = controlTree.ID(page, "writing-goal-mode-daily")
	focusTimerToggleID     = controlTree.ID(page, "focus-timer-toggle")
	focusTimerResetID      = controlTree.ID(page, "focus-timer-reset")
	writingGoalPresets     = [...]int{0, 500, 1000, 2000, 5000}

	dailyProgressMu    sync.Mutex
	dailyProgressCache = map[string]*dailyProgressEntry{}
)

type dailyProgressEntry struct {
	disk   session.DailyProgressState
	memory session.DailyProgressState
}

func formatSignedWordDelta(delta int) string {
	if delta > 0 {
		return "+" + strconv.Itoa(delta)
	}
	return strconv.Itoa(delta)
}

func dailyProgressStorePath(settingsStore *session.PreferencesStore) string {
	if settingsStore != nil && settingsStore.Path != "" {
		return filepath.Join(filepath.Dir(settingsStore.Path), session.DailyProgressFileName)
	}
	if store, err := defaultPreferencesStore(); err == nil && store.Path != "" {
		return filepath.Join(filepath.Dir(store.Path), session.DailyProgressFileName)
	}
	return ""
}

func observeDailyProgress(settingsStore *session.PreferencesStore, current *session.Document, proseWords int, now time.Time) int {
	if current == nil {
		return 0
	}
	storePath := dailyProgressStorePath(settingsStore)
	cacheKey := storePath
	if cacheKey == "" {
		cacheKey = "<memory>"
	}
	dailyProgressMu.Lock()
	defer dailyProgressMu.Unlock()

	entry := dailyProgressCache[cacheKey]
	if entry == nil {
		entry = &dailyProgressEntry{}
		if storePath != "" {
			if loaded, err := (session.DailyProgressStore{Path: storePath}).Load(); err == nil {
				entry.disk = loaded
			}
		}
		dailyProgressCache[cacheKey] = entry
	}
	if current.Path != "" {
		docKey := session.DailyDocKey(current.Path)
		docNet, _, changed := entry.disk.Observe(docKey, proseWords, now)
		if changed && storePath != "" {
			_ = (session.DailyProgressStore{Path: storePath}).Save(entry.disk)
		}
		return docNet
	}
	memKey := "untitled:" + strconv.Itoa(current.ID)
	docNet, _, _ := entry.memory.Observe(memKey, proseWords, now)
	return docNet
}

const defaultFocusTimerSeconds = 25 * 60

type focusTimerState struct {
	running   bool
	remaining time.Duration
	deadline  time.Time
}

func (ft *focusTimerState) currentRemaining(now time.Time) time.Duration {
	if ft.running {
		rem := ft.deadline.Sub(now)
		if rem <= 0 {
			ft.running = false
			ft.remaining = 0
			return 0
		}
		return rem
	}
	if ft.remaining <= 0 {
		return defaultFocusTimerSeconds * time.Second
	}
	return ft.remaining
}

func (ft *focusTimerState) toggle(now time.Time) {
	if ft.running {
		ft.remaining = max(0, ft.deadline.Sub(now))
		ft.running = false
		return
	}
	rem := ft.remaining
	if rem <= 0 {
		rem = defaultFocusTimerSeconds * time.Second
	}
	ft.remaining = rem
	ft.deadline = now.Add(rem)
	ft.running = true
}

func (ft *focusTimerState) reset() {
	ft.running = false
	ft.remaining = defaultFocusTimerSeconds * time.Second
}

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

	modeY := bounds.Y + 26
	modeDaily := state.preferences.WritingGoalMode == "daily"
	modeW := (bounds.Width - 4) / 2
	paintAIButton(canvas, palette, writingGoalModeTotalID, local("全篇总字数", "Total words"), ui.Rect{X: bounds.X, Y: modeY, Width: modeW, Height: 20}, !modeDaily, func() {
		prefs := state.preferences
		prefs.WritingGoalMode = "total"
		state.changeSettings(prefs)
	})
	paintAIButton(canvas, palette, writingGoalModeDailyID, local("今日净增", "Today's net"), ui.Rect{X: bounds.X + modeW + 4, Y: modeY, Width: modeW, Height: 20}, modeDaily, func() {
		prefs := state.preferences
		prefs.WritingGoalMode = "daily"
		state.changeSettings(prefs)
	})

	barY := modeY + 26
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

	if !state.labEnabled(labFocusTimer) {
		state.panels.focusTimer.running = false
		return
	}

	// Quiet 25-minute Focus Timer row
	timerY := barY + 28
	now := time.Now()
	rem := state.panels.focusTimer.currentRemaining(now)
	if state.panels.focusTimer.running {
		canvas.RequestFrame()
	}
	totalSec := int((rem + 999*time.Millisecond) / time.Second)
	mm := totalSec / 60
	ss := totalSec % 60
	timerLabel := fmt.Sprintf(local("专注计时 %02d:%02d", "Focus %02d:%02d"), mm, ss)
	resetRect := ui.Rect{X: bounds.Right() - 44, Y: timerY, Width: 44, Height: 22}
	toggleRect := ui.Rect{X: resetRect.X - 48, Y: timerY, Width: 44, Height: 22}
	canvas.Label(timerLabel, ui.Rect{X: bounds.X, Y: timerY + 2, Width: max(60, toggleRect.X-bounds.X-6), Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.inkSecondary})
	toggleText := local("开始", "Start")
	if state.panels.focusTimer.running {
		toggleText = local("暂停", "Pause")
	}
	button(canvas, focusTimerToggleID, toggleText, toggleRect, state.panels.focusTimer.running, palette, func() {
		state.panels.focusTimer.toggle(time.Now())
	})
	button(canvas, focusTimerResetID, local("重置", "Reset"), resetRect, false, palette, func() {
		state.panels.focusTimer.reset()
	})
}
