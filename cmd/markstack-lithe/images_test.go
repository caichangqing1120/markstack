package main

import "testing"

func TestWorkspaceImagePath(t *testing.T) {
	for in, want := range map[string]string{"../img/a.png": "img/a.png", "x%20y.png": "docs/x y.png", "https://example.org/a.png": "", "../../a.png": "", "%2Ftmp/x.png": "", "file:///etc/test.png": "", "bad%5Cimage.png": "", "a.exe": ""} {
		if got := imagePath("docs/a.md", in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
