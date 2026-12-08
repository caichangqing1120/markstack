package session

import (
	"path/filepath"
	"testing"
)

func TestDefaultSnapshotDirIsolatedInTestsAndHeadless(t *testing.T) {
	t.Setenv("MARKSTACK_SNAPSHOTS_DIR", "")
	if got := DefaultSnapshotDir(); got != "" {
		t.Fatalf("DefaultSnapshotDir() inside go test = %q, want empty", got)
	}
	t.Setenv("VIVA_HEADLESS", "1")
	if got := DefaultSnapshotDir(); got != "" {
		t.Fatalf("DefaultSnapshotDir() under VIVA_HEADLESS=1 = %q, want empty", got)
	}
	custom := filepath.Join(t.TempDir(), "custom-snapshots")
	t.Setenv("MARKSTACK_SNAPSHOTS_DIR", custom)
	if got := DefaultSnapshotDir(); got != custom {
		t.Fatalf("DefaultSnapshotDir() with explicit override = %q, want %q", got, custom)
	}
}
