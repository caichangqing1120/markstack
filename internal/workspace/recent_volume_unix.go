//go:build !windows

package workspace

import (
	"runtime"
	"strings"
)

// Skip common external mount points before the first stat. An explicit open
// still works even if an automatic snippet is unavailable.
func recentPreviewVolume(path string) bool {
	switch runtime.GOOS {
	case "darwin":
		return !strings.HasPrefix(path, "/Volumes/") && !strings.HasPrefix(path, "/Network/")
	case "linux":
		return !strings.HasPrefix(path, "/media/") && !strings.HasPrefix(path, "/run/media/") && !strings.HasPrefix(path, "/mnt/")
	default:
		return true
	}
}
