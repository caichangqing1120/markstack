package historydiff

import (
	"testing"
	"time"
)

func TestDiffLinesAndRelativeTime(t *testing.T) {
	snap := "alpha\nbeta\ngamma\n"
	curr := "alpha\nbeta updated\ngamma\ndelta\n"
	res := DiffLines(snap, curr)
	if res.Added != 2 || res.Removed != 1 {
		t.Fatalf("unexpected diff counts: added=%d removed=%d", res.Added, res.Removed)
	}
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	if got := RelativeTime(now.Add(-5*time.Minute), now, true); got != "5 分钟前" {
		t.Fatalf("zh relative time = %q", got)
	}
	if got := RelativeTime(now.Add(-2*time.Hour), now, false); got != "2h ago" {
		t.Fatalf("en relative time = %q", got)
	}
}
