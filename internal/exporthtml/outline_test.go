package exporthtml

import (
	"strings"
	"testing"
)

func TestOfflineOutlineFollowsHeadingsWithoutScripts(t *testing.T) {
	for _, language := range []string{"en", "zh"} {
		data, err := RenderMarkdownWithOptions([]byte("# 章节 A\n\n## 章节 B\n\n## 章节 B\n"), nil, Options{Language: language})
		if err != nil {
			t.Fatal(err)
		}
		assertInertDOM(t, data)
		contents, top := "目录", "返回顶部"
		if language == "en" {
			contents, top = "Contents", "Back to top"
		}
		for _, want := range []string{"scroll-target-group:auto", ":target-current", "scroll-snap-align:center", "prefers-reduced-motion", `<details><summary aria-controls="ms-outline-links">` + contents, "href=\"#top\">" + top, "href=\"#ms-h-3\"", "default-src 'none'"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s missing %q", language, want)
			}
		}
	}
}
