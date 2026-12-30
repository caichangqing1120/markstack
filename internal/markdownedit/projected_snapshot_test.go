package markdownedit

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestProjectedSnapshotMatchesIndependentParses(t *testing.T) {
	for _, src := range []string{
		"", "# Center\n\n甲 *乙* ~~丙~~ ==丁== $e^2$\n\n- \n- [x] 任务\n  1. 子项\n\n---\n",
		"---\ntitle: 测试\n---\n\n> 提示\n\n~~~go\nx := 3\n~~~\n\n$$\na+b\n$$\n",
		"甲\n---\n\n![图片](a.png)\n\n[题](demo.md) [^1]\n\n[^1]: 测试\n\n|a|b|\n|---|---|\n|1|2|\n",
		"> [!NOTE]\n> 提示\n\n* 嵌套\n  * 子项\n\n<div>test</div>\n",
	} {
		for _, nl := range []string{"\n", "\r\n"} {
			raw := []byte(strings.ReplaceAll(src, "\n", nl))
			check := func(s *Snapshot, want []byte) {
				t.Helper()
				if s.Preview == nil || !reflect.DeepEqual(*s.Preview, ParseProjection(want)) {
					t.Fatalf("preview differs: %q", want)
				}
				expected := ParseSnapshot(want)
				if !reflect.DeepEqual(s.Blocks, expected.Blocks) || !reflect.DeepEqual(s.Skeleton, expected.Skeleton) || s.HasLinkDefs != expected.HasLinkDefs || !bytes.Equal(s.Source, want) {
					t.Fatalf("command metadata differs: %q", want)
				}
			}
			s := ParseProjectedSnapshot(bytes.Clone(raw))
			check(s, raw)
			final := append(bytes.Clone(raw), []byte(nl+nl+"- 临时"+nl)...)
			after, err := s.Reparse(len(raw), len(raw), string(final[len(raw):]), false)
			if err != nil {
				t.Fatal(err)
			}
			check(after, final)
			check(s, raw)
		}
	}
}
