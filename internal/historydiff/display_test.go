package historydiff

import "testing"

func TestDisplaySelectionMapsExpandedTabsAndReplacementCharacters(t *testing.T) {
	raw := "甲\t\xff\xfe字"
	display := DisplayText(raw)
	if display != "甲    ��字" {
		t.Fatalf("display = %q", display)
	}
	spans := DisplaySpans(raw, []InlineSpan{{Start: 6, End: 9, Changed: true}})
	if len(spans) != 1 || display[spans[0].Start:spans[0].End] != "字" || RawOffset(raw, spans[0].Start) != 6 {
		t.Fatalf("wrong offsets %+v", spans)
	}
	var s Selection
	s.Begin(Point{Line: 1, Offset: len("乙")})
	s.Move(Point{Line: 0, Offset: 3})
	s.End()
	if got := s.Text([]string{"甲\t字", "乙丙"}, nil); got != "\t字\n乙" {
		t.Fatal(got)
	}
	if got := s.Text(nil, []Line{{Text: "甲\t字"}, {Text: "乙丙"}}); got != "\t字\n乙" {
		t.Fatal(got)
	}
	s.Begin(Point{})
	s.End()
	if _, _, ok := s.Ordered(); ok {
		t.Fatal("empty selection")
	}
}
