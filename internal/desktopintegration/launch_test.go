package desktopintegration

import (
	"strings"
	"testing"
)

func TestWindowLaunchParsingKeepsEncodedPaths(t *testing.T) {
	paths, newWindow := WindowCLIArgs([]string{"--new-window", "note.md"})
	if len(paths) != 1 || paths[0] != "note.md" || !newWindow {
		t.Fatalf("args: %v %v", paths, newWindow)
	}
	if !strings.Contains(WindowsCLILauncher("C:\\100%\\app.exe"), "100%%") {
		t.Fatal("launcher mangled the path")
	}
}
