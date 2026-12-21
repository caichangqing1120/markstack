package grapheme

import "testing"

func TestNextMatchesClusterBoundaries(t *testing.T) {
	cases := []struct {
		value string
		want  []int
	}{
		{"", []int{}},
		{"abc", []int{1, 2, 3}},
		{"\r\n", []int{2}},
		{"a\r\nb", []int{1, 3, 4}},
		{"中", []int{3}},
		{"e\u0301x", []int{3, 4}},
		{"👨\u200d👩\u200d👧\u200d👦a", []int{25, 26}},
		{"👍🏽!", []int{8, 9}},
		{"🇨🇳🇯🇵", []int{8, 16}},
		{"a\u0301\u0302b", []int{5, 6}},
		{"\u1100\u1161\u11A8", []int{9}},
		{"\u0915\u094D\u0915X", []int{9, 10}},
		{"\u0915\u094D\u0915\u094D\u0915", []int{15}},
		{"\u0915\u093E\u0915", []int{6, 9}},
		{"a\u0000\u0301b", []int{1, 2, 4, 5}},
		{"\u0915\u094D\u200D\u0915", []int{12}},
		{"\u0600a", []int{3}},
	}
	for _, tc := range cases {
		var got []int
		for at := 0; at < len(tc.value); {
			at = Next(tc.value, at)
			got = append(got, at)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("Next(%q) boundaries = %v, want %v", tc.value, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("Next(%q) boundaries = %v, want %v", tc.value, got, tc.want)
			}
		}
		for _, want := range tc.want {
			if !Boundary(tc.value, want) {
				t.Fatalf("Boundary(%q, %d) = false, want true", tc.value, want)
			}
			if prev := Previous(tc.value, want); want > 0 && prev == want {
				t.Fatalf("Previous(%q, %d) did not move back", tc.value, want)
			}
		}
		for at := 1; at < len(tc.value); at++ {
			inside := true
			for _, want := range tc.want {
				if want == at {
					inside = false
				}
			}
			if inside && Boundary(tc.value, at) {
				t.Fatalf("Boundary(%q, %d) = true, want false", tc.value, at)
			}
		}
	}
}

func TestPreviousWalksBackOneCluster(t *testing.T) {
	cases := []struct {
		value string
		from  int
		want  int
	}{
		{"abc", 3, 2},
		{"e\u0301x", 3, 0},
		{"👨\u200d👩\u200d👧\u200d👦a", 26, 25},
		{"🇨🇳🇯🇵", 16, 8},
		{"a\r\n", 3, 1},
		{"\u0915\u094D\u0915X", 10, 9},
		{"\u0915\u094D\u0915X", 9, 0},
	}
	for _, tc := range cases {
		if got := Previous(tc.value, tc.from); got != tc.want {
			t.Fatalf("Previous(%q, %d) = %d, want %d", tc.value, tc.from, got, tc.want)
		}
	}
}
