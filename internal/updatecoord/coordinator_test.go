package updatecoord

import (
	"testing"
	"time"

	"markstack/internal/updater"
)

type fakeTimer struct{ stopped bool }

func (t *fakeTimer) Stop() bool { s := t.stopped; t.stopped = true; return s }

func TestH95UpdateCoordinator(t *testing.T) {
	t.Run("source-channel-and-feed-selection", func(t *testing.T) {
		if SelectedUpdateChannel("", "beta") != "beta" || SelectedUpdateChannel("stable", "beta") != "stable" || SelectedUpdateChannel("", "stable") != "stable" {
			t.Fatal("channel selection mismatch")
		}
		if SelectedUpdateSource("", false) != updater.SourceCNB || SelectedUpdateSource("", true) != updater.SourceGitHub {
			t.Fatal("source selection mismatch")
		}
		if SelectedUpdateSource(updater.SourceGitHub, false) != updater.SourceGitHub || SelectedUpdateSource(updater.SourceCNB, true) != updater.SourceCNB {
			t.Fatal("explicit source ignored")
		}
		if got := UpdateFeedURL("stable", "beta", "own", "beta-feed", "stable-feed"); got != "stable-feed" {
			t.Fatalf("stable feed = %q", got)
		}
		if got := UpdateFeedURL("beta", "stable", "own", "beta-feed", "stable-feed"); got != "beta-feed" {
			t.Fatalf("beta feed = %q", got)
		}
		if got := UpdateFeedURL("stable", "stable", "own", "", ""); got != "own" {
			t.Fatalf("own feed = %q", got)
		}
		full, short := UpdateSourceLabels(updater.SourceCNB, func(zh, en string) string {
			if zh != "" {
				return zh
			}
			return en
		})
		if full != "CNB 国内源" || short != "CNB 国内源" {
			t.Fatalf("labels = %q %q", full, short)
		}
	})

	t.Run("stale-generation-timer-never-fires", func(t *testing.T) {
		var scheduled []struct {
			fn      func()
			timer   *fakeTimer
			stopped bool
		}
		coord := &Coordinator{Schedule: func(delay time.Duration, fn func()) Timer {
			timer := &fakeTimer{}
			scheduled = append(scheduled, struct {
				fn      func()
				timer   *fakeTimer
				stopped bool
			}{fn: fn, timer: timer})
			return timer
		}}
		fired := 0
		coord.Arm(time.Second, func(gen uint64) { fired++ })
		coord.Arm(time.Second, func(gen uint64) { fired++ })
		if len(scheduled) != 2 || !scheduled[0].timer.stopped {
			t.Fatal("previous timer was not stopped")
		}
		// Fire the stale first timer callback: generation check must drop it.
		scheduled[0].fn()
		if fired != 0 {
			t.Fatalf("stale timer fired %d times", fired)
		}
		scheduled[1].fn()
		if fired != 1 {
			t.Fatalf("current timer fired %d times", fired)
		}
		// A closed coordinator rejects callbacks even for its last generation.
		gen := coord.Arm(time.Second, func(uint64) { fired++ })
		coord.Close()
		if coord.IsCurrent(gen) {
			t.Fatal("closed coordinator still current")
		}
		scheduled[len(scheduled)-1].fn()
		if fired != 1 {
			t.Fatalf("closed timer fired: %d", fired)
		}
	})

	t.Run("format-diagnostics", func(t *testing.T) {
		got := FormatDiagnostics(Diagnostics{
			Version: "v2.0.0", Channel: "stable", Commit: "abc123",
			UpdateChannel: "beta", UpdateSource: updater.SourceGitHub,
			Platform: "darwin/arm64", GoVersion: "go1.25", VivaVersion: "v0.7.1",
		})
		for _, want := range []string{"MarkStack: v2.0.0", "Channel: stable", "Commit: abc123", "Update channel: beta", "Update source: github", "Platform: darwin/arm64", "Go: go1.25", "Viva: v0.7.1"} {
			if !containsLine(got, want) {
				t.Fatalf("diagnostics missing %q:\n%s", want, got)
			}
		}
	})
}

func containsLine(text, want string) bool {
	for _, line := range splitLines(text) {
		if line == want {
			return true
		}
	}
	return false
}

func splitLines(text string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lines = append(lines, text[start:i])
			start = i + 1
		}
	}
	lines = append(lines, text[start:])
	return lines
}
