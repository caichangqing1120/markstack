package workspace

import (
	"path/filepath"
	"testing"
)

func TestImageRootAcceptsOnlyKnownShortComponents(t *testing.T) {
	// Windows temporary directories often use a short user name and long
	// trailing folders. SavedLocation already contains the normalized long name.
	long := "C:/Users/runneradmin/AppData/Local/Temp/Article Folder"
	short := "C:/Users/RUNNER~1/AppData/Local/Temp/ARTICL~1"
	for _, root := range []string{"C:/Users/RUNNER~1/AppData/Local/Temp/Article Folder", "c:/users/runneradmin/AppData/Local/Temp/Articl~1", short} {
		if got := imageAliasRelative(long, short, root+"/assets/相片.png"); filepath.ToSlash(got) != "assets/相片.png" {
			t.Errorf("failed to resolve known alias %q", got)
		}
	}
	for _, target := range []string{"C:/Users/RUNNER~2/AppData/Local/Temp/Article Folder/x.png", short + "-sibling/x.png", short + "/../outside/x.png", "D:/Users/RUNNER~1/AppData/Local/Temp/Article Folder/x.png", short} {
		if got := imageAliasRelative(long, short, target); got != "" {
			t.Errorf("untrusted alias %q returned %q", target, got)
		}
	}
}
