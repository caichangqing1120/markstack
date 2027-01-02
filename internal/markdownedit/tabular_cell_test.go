package markdownedit

import "testing"

func TestTabularCellNumbersOnly(t *testing.T) {
	for _, value := range []string{"0", "-23.5", "0.2%", "10 %", "￥1,234.00", "£15", "  2026/01/01  ", "2027.01.02", "2026-12-31"} {
		if !TabularCell(value) {
			t.Errorf("missed %q", value)
		}
	}
	for _, value := range []string{"", "  ", "word", "中文", "NaN", "01.02.03", "2026-02-30", "a1", "3kg", "1\n2", "12\r", "**123**", "123 text"} {
		if TabularCell(value) {
			t.Errorf("unexpected numeric style %q", value)
		}
	}
}
