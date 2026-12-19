package markdownsyntax

import "testing"

func TestHeadingSlugAndAnchorDedup(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"第二章 设计", "第二章-设计"},
		{"Hello, World! 2026", "hello-world-2026"},
		{"  foo_bar-baz  ", "foo_bar-baz"},
		{"节", "节"},
	}
	for _, tc := range cases {
		if got := HeadingSlug(tc.title); got != tc.want {
			t.Fatalf("HeadingSlug(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}

	used := make(map[string]int)
	wantAnchors := []string{"节", "节-1", "节-2"}
	for i, want := range wantAnchors {
		if got := HeadingAnchor("节", used); got != want {
			t.Fatalf("dedup[%d] = %q, want %q", i, got, want)
		}
	}
	// Pre-existing explicit "节-1" heading followed by duplicate "节" skips collision.
	used2 := make(map[string]int)
	if got := HeadingAnchor("节-1", used2); got != "节-1" {
		t.Fatalf("explicit = %q", got)
	}
	if got := HeadingAnchor("节", used2); got != "节" {
		t.Fatalf("first = %q", got)
	}
	if got := HeadingAnchor("节", used2); got != "节-2" {
		t.Fatalf("second = %q, want 节-2", got)
	}
}
