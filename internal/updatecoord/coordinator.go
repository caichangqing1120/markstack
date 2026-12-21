// Package updatecoord holds the pure Go update source selection, generation
// timer and update coordination helpers used by the desktop shell.
package updatecoord

import (
	"runtime"
	"strings"
	"sync"
	"time"

	"markstack/internal/buildinfo"
	"markstack/internal/i18n"
	"markstack/internal/updater"
)

// Timer is the minimal timer surface used by Coordinator.
type Timer interface {
	Stop() bool
}

type afterFuncTimer struct{ *time.Timer }

func (t afterFuncTimer) Stop() bool { return t.Timer.Stop() }

// Scheduler schedules fn after delay; tests may inject a fake.
type Scheduler func(delay time.Duration, fn func()) Timer

// Coordinator tracks automatic-update generations so a stale timer never
// triggers a check after settings changed, the window closed, or a newer timer
// was armed.
type Coordinator struct {
	mu         sync.Mutex
	generation uint64
	timer      Timer
	Schedule   Scheduler
	closed     bool
}

// NewCoordinator returns a Coordinator using time.AfterFunc.
func NewCoordinator() *Coordinator {
	return &Coordinator{Schedule: func(delay time.Duration, fn func()) Timer {
		return afterFuncTimer{time.AfterFunc(delay, fn)}
	}}
}

// Generation returns the current generation.
func (c *Coordinator) Generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

// StopTimer bumps the generation and stops any armed timer.
func (c *Coordinator) StopTimer() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// Armed reports whether a timer is currently scheduled.
func (c *Coordinator) Armed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && c.timer != nil
}

// Arm bumps the generation, stops the previous timer and schedules callback
// for the new generation. The callback receives the generation it was armed
// with and is skipped by IsCurrent when stale.
func (c *Coordinator) Arm(delay time.Duration, callback func(generation uint64)) uint64 {
	c.mu.Lock()
	c.generation++
	generation := c.generation
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if c.closed {
		c.mu.Unlock()
		return generation
	}
	schedule := c.Schedule
	if schedule == nil {
		schedule = func(d time.Duration, fn func()) Timer { return afterFuncTimer{time.AfterFunc(d, fn)} }
	}
	var handle Timer
	handle = schedule(delay, func() {
		c.mu.Lock()
		if c.timer == handle {
			c.timer = nil
		}
		current := !c.closed && generation == c.generation
		c.mu.Unlock()
		if !current {
			return
		}
		if callback != nil {
			callback(generation)
		}
	})
	c.timer = handle
	c.mu.Unlock()
	return generation
}

// IsCurrent reports whether generation is still the active generation.
func (c *Coordinator) IsCurrent(generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && generation == c.generation
}

// Close permanently stops timers and rejects future callbacks.
func (c *Coordinator) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.generation++
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// SelectedUpdateChannel returns preferred when valid, else the installed
// channel (beta or stable).
func SelectedUpdateChannel(preferred, installed string) string {
	if preferred == "beta" || preferred == "stable" {
		return preferred
	}
	if installed == "beta" {
		return "beta"
	}
	return "stable"
}

// SelectedUpdateSource returns preferred when valid, else CNB for Chinese UI
// and GitHub for English UI.
func SelectedUpdateSource(preferred string, englishUI bool) string {
	if preferred == updater.SourceCNB || preferred == updater.SourceGitHub {
		return preferred
	}
	if englishUI {
		return updater.SourceGitHub
	}
	return updater.SourceCNB
}

// UpdateEnglishUI reports whether the resolved UI locale should be treated as
// English for update source selection.
func UpdateEnglishUI(language string, locale *i18n.LocaleResolver) bool {
	preference, err := i18n.ParseLocale(language)
	if err != nil {
		preference = i18n.System
	}
	resolved := preference
	if locale != nil {
		resolved = locale.Resolve(preference)
	}
	return resolved != i18n.ZhCN && resolved != i18n.ZhTW
}

// EffectiveUpdateSource resolves the active update source from preferences.
func EffectiveUpdateSource(preferred string, englishUI bool) string {
	return SelectedUpdateSource(preferred, englishUI)
}

// UpdateSourceLabels returns full and short labels for source.
func UpdateSourceLabels(source string, local func(string, string) string) (fullLabel, shortLabel string) {
	if updater.NormalizeSource(source) == updater.SourceCNB {
		return local("CNB 国内源", "CNB"), local("CNB 国内源", "CNB")
	}
	return local("GitHub 官方源", "GitHub"), local("GitHub 官方", "GitHub")
}

// UpdateFeedURL selects the feed URL for channel.
func UpdateFeedURL(channel, installed, own, beta, stable string) string {
	switch channel {
	case "beta":
		if beta != "" {
			return beta
		}
	case "stable":
		if stable != "" {
			return stable
		}
	}
	if channel == installed {
		return own
	}
	return ""
}

// Diagnostics holds the fields assembled for copy-diagnostics.
type Diagnostics struct {
	Version          string
	Channel          string
	Commit           string
	UpdateChannel    string
	UpdateSource     string
	Platform         string
	GoVersion        string
	VivaVersion      string
	InstalledChannel string
	EnglishUI        bool
}

// FormatDiagnostics builds the plain text diagnostics block.
func FormatDiagnostics(info Diagnostics) string {
	platform := info.Platform
	if platform == "" {
		platform = runtime.GOOS + "/" + runtime.GOARCH
	}
	goVersion := info.GoVersion
	if goVersion == "" {
		goVersion = runtime.Version()
	}
	installed := info.InstalledChannel
	if installed == "" {
		installed = buildinfo.Channel
	}
	return strings.Join([]string{
		"MarkStack: " + info.Version,
		"Channel: " + info.Channel,
		"Commit: " + info.Commit,
		"Update channel: " + SelectedUpdateChannel(info.UpdateChannel, installed),
		"Update source: " + EffectiveUpdateSource(info.UpdateSource, info.EnglishUI),
		"Platform: " + platform,
		"Go: " + goVersion,
		"Viva: " + info.VivaVersion,
	}, "\n")
}
