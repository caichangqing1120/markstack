package markdownedit

import (
	"reflect"
	"testing"
)

func TestLocateInlinesMatchesIndependentParses(t *testing.T) {
	for _, source := range []string{
		"", "\xff", "  \r\n\r\n", "\ufeff# 标题\r\n\r\n前文 **粗体** *保留*\r\n",
		"前文\n**内层**\n\n***末尾***", "[**链接**][ref]\n\n[ref]: doc.md#节\n",
		"> 甲 ==高亮==\n> 乙 ~~删除~~\n\n---\n\n- [x] *第一项*\n- 第二项\n",
		"> [!NOTE] 标题\n> **提示**\n\n1. 项目\n   - 内层\n",
		"---\ntitle: demo\n---\n# 第一章\n\n![*说明*](a.png) 和 <kbd>⌘</kbd>\n",
		"标题\n===\n\n| A | B |\n|---|---|\n| x | `y` |\n",
		"```go\nvar x = 1\n```\n\n数学 $x$ :smile: \n\n$$\nE=mc^2\n$$",
		" &amp; \\*raw\\* a_b_c\n\n<https://example.com> [[note#section|label]]\n",
	} {
		t.Run(source, func(t *testing.T) {
			calls := 0
			want := Parse([]byte(source))
			LocateInlinesWithBlocks(source, func(got []Block) {
				calls++
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("editable block projection changed for %q", source)
				}
			})
			if calls != 1 {
				t.Fatalf("visitor called %d times", calls)
			}
			locator, spans := LocateInlines(source)
			if want := NewLocator([]byte(source)); !reflect.DeepEqual(locator, want) {
				t.Fatalf("locator differs for %q", source)
			}
			if want := ParseInlines([]byte(source)); !reflect.DeepEqual(spans, want) {
				t.Fatalf("inlines differ: got %+v want %+v", spans, want)
			}
		})
	}
}
