package command

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkMEHTMLBlockInput(b *testing.B) {
	for _, size := range []int{100 << 10, 1 << 20} {
		input := []byte(`<p>A&amp;<b title='keep'>中文</b>tail</p>` + strings.Repeat("<p>untouched paragraph</p>\r\n", size/28) + `<custom data-x=' keep '>opaque</custom>`)
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			b.ReportAllocs()
			b.ReportMetric(float64(len(input)), "source-B")
			for range b.N {
				r := ReplaceBlockRange(input, 0, 1, len("A&中"), "新<&", "\r\n")
				if r.Err != nil {
					b.Fatal(r.Err)
				}
			}
		})
	}
}
