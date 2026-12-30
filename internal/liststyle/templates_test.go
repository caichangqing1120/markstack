package liststyle

import (
	"slices"
	"testing"
)

func TestListTemplateGallery(t *testing.T) {
	for _, ordered := range []bool{false, true} {
		set := Gallery(ordered)
		if len(set) != 8 {
			t.Fatalf("expected eight samples: %v", set)
		}
		seen := map[string]bool{}
		for _, sample := range set {
			if sample.ZH == "" || sample.EN == "" || seen[sample.ID] || !Valid(sample.ID, ordered) || Valid(sample.ID, !ordered) {
				t.Errorf("invalid card %+v", sample)
			}
			seen[sample.ID] = true
			for _, s := range sample.Example() {
				if s == "" {
					t.Fatal("blank preview")
				}
			}
		}
	}
	if a := Gallery(true)[1].Example(); !slices.Equal(a[:], []string{"一、", "（一）", "（二）", "二、"}) {
		t.Errorf("%v", a)
	}
	if a := Gallery(false)[0].Example(); !slices.Equal(a[:], []string{"•", "◦", "◦", "•"}) {
		t.Errorf("%v", a)
	}
	for _, id := range []string{"upper-paren", "lower-dot", "lower-paren"} {
		if !Valid(id, true) {
			t.Fatal("legacy ordered preference", id)
		}
	}
	for _, id := range []string{"circle", "square", "check"} {
		if !Valid(id, false) {
			t.Fatal("legacy bullet preference", id)
		}
	}
	if Valid("bogus", true) || Valid("bogus", false) {
		t.Fatal("unknown preference")
	}
}

func TestListTemplateMarkers(t *testing.T) {
	for _, tt := range []struct {
		id   string
		path []int
		want string
	}{
		{"ordered-dot", []int{3, 2, 1}, "3.2.1"}, {"ordered-dot", []int{0}, "0."},
		{"chinese", []int{10}, "十、"}, {"chinese", []int{1, 2}, "（二）"},
		{"chinese", []int{2, 1, 4}, "4."}, {"chinese", []int{1, 1, 1, 3}, "（3）"},
		{"chinese", []int{1, 1, 1, 1, 1}, "①"}, {"chinese", []int{101}, "一百零一、"},
		{"chinese", []int{110}, "一百一十、"}, {"chinese", []int{2024}, "二千零二十四、"},
		{"chinese-paren", []int{1, 5}, "5."}, {"upper-dot", []int{27}, "AA."},
		{"ordered-alpha", []int{5, 28}, "ab."}, {"ordered-padded", []int{8}, "08."},
		{"ordered-paren", []int{1, 3}, "c)"}, {"ordered-points", []int{1, 1}, "○"},
		{"disc", []int{1, 1, 1}, "▪"}, {"diamond", []int{1, 2}, "◇"}, {"star", []int{1, 1}, "✧"},
		{"pin", []int{2}, "📌"}, {"rocket", []int{2, 3}, "✈️"}, {"idea", []int{1}, "💡"},
	} {
		if got := Marker(tt.id, tt.path...); got != tt.want {
			t.Errorf("%s %v=%q want %q", tt.id, tt.path, got, tt.want)
		}
	}
}

func TestMixedOutlineStartsAtFirstNumberedAncestor(t *testing.T) {
	var sheet Sheet
	sheet.Refresh("- root\n  - text\n\n   2. step\n      1. substep\n   3. after\n9. end\n", nil, "", "")
	for i, want := range []string{"•", "◦", "2.", "2.1", "3.", "9."} {
		if got := sheet.Label(i, -1, ""); got != want {
			t.Errorf("item %d label %q, want %q", i, got, want)
		}
	}
}
