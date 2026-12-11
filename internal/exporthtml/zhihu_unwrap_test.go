package exporthtml

import (
	"bytes"
	htmlnode "golang.org/x/net/html"
	"strings"
	"testing"
)

func TestZhihuSanitizesDescendantsBeforeUnwrapping(t *testing.T) {
	root, err := htmlnode.Parse(strings.NewReader(`<section><details><summary class="bad">Title</summary><h1 style="color:red" class="bad">Heading</h1><svg><rect/><text>Diagram</text></svg><script>bad()</script><p class="bad">Body</p></details></section>`))
	if err != nil {
		t.Fatal(err)
	}
	sanitizeForZhihu(root)
	var out bytes.Buffer
	if err := htmlnode.Render(&out, root); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, bad := range []string{"<section", "<details", "<svg", "<rect", "<text", "<h1", "class=", "style=", "bad()"} {
		if strings.Contains(got, bad) {
			t.Fatalf("leaked %q: %s", bad, got)
		}
	}
	if !strings.Contains(got, "<h2>Heading</h2>") || !strings.Contains(got, "Diagram") {
		t.Fatalf("semantic content lost: %s", got)
	}
}
