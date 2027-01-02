package markdownview

import (
	"slices"
	"testing"
)

func TestTableColumnWidthsRespectPinsAndFit(t *testing.T) {
	for _, tc := range []struct {
		width        float32
		equal        bool
		pinned, want []float32
	}{
		{220, false, nil, []float32{64, 78, 78}},
		{100, false, nil, []float32{66, 66, 66}},
		{300, true, nil, []float32{100, 100, 100}},
		{728, false, nil, []float32{128, 200, 400}},
		{220, true, []float32{70, 80, 70}, []float32{70, 80, 70}},
	} {
		cols := []float32{64, 100, 200}
		got := FitTableColumns(cols, tc.width, tc.equal, tc.pinned)
		if !slices.Equal(cols, tc.want) || got != cols[0]+cols[1]+cols[2] {
			t.Fatalf("width %v got %v, %v want %v", tc.width, cols, got, tc.want)
		}
	}
}
