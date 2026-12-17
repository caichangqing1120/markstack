package workspace

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func recentPreviewVolume(path string) bool {
	volume := filepath.VolumeName(path)
	if strings.HasPrefix(volume, "\\\\") {
		return false
	}
	root, err := windows.UTF16PtrFromString(volume + "\\")
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_FIXED
}
