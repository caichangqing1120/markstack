package aiclient

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAssembleContextBoundsUTF8AndPreservesInputs(t *testing.T) {
	items := []ContextItem{{ID: "draft", Title: "未保存", Text: strings.Repeat("中文🙂", 30)}, {ID: "note", Title: "Note", Text: "The end stays visible."}}
	before := append([]ContextItem(nil), items...)
	for total := 1; total < 150; total++ {
		result, err := AssembleContext(items, total, 80)
		if err != nil {
			t.Fatal(err)
		}
		used := 0
		for i, item := range result {
			used += len(item.Text)
			if !utf8.ValidString(item.Text) || len(item.Text) > 80 || item.ID != items[i].ID || item.Title != items[i].Title {
				t.Fatalf("budget %d returned an invalid attachment: %+v", total, item)
			}
		}
		if used > total || !result[0].Truncated || !reflect.DeepEqual(items, before) {
			t.Fatalf("budget %d used %d bytes or mutated input: %+v", total, used, result)
		}
	}
	result, err := AssembleContext(items[:1], 80, 80)
	if err != nil || !strings.Contains(result[0].Text, contextOmission) || !strings.HasSuffix(items[0].Text, strings.Split(result[0].Text, contextOmission)[1]) {
		t.Fatalf("head/tail omission is missing: %+v, %v", result, err)
	}
	result[0].Title = "Changed output"
	if items[0].Title != "未保存" {
		t.Fatal("output shares caller's item backing array")
	}
}

func TestAssembleContextKeepsCompleteAndRejectsInvalidInput(t *testing.T) {
	items := []ContextItem{{ID: "one", Title: "A", Text: "完整 text"}, {ID: "two", Text: "", Truncated: true}}
	got, err := AssembleContext(items, 100, 100)
	if err != nil || !reflect.DeepEqual(got, items) {
		t.Fatalf("complete input changed: %+v, %v", got, err)
	}
	for _, limits := range [][2]int{{0, 10}, {10, 0}, {-1, 10}} {
		if _, err := AssembleContext(items, limits[0], limits[1]); err == nil {
			t.Fatal("accepted an invalid byte budget")
		}
	}
	if _, err := AssembleContext([]ContextItem{{Text: "\xff"}}, 10, 10); err == nil {
		t.Fatal("accepted invalid UTF-8 context")
	}
}

func TestAssembleContextIncludesSerializedMetadata(t *testing.T) {
	items := []ContextItem{{ID: "one", Text: strings.Repeat("中文🙂", 30), OverheadBytes: 40}, {ID: "two", Text: strings.Repeat("tail", 30), OverheadBytes: 25}}
	result, err := AssembleContext(items, 160, 100)
	if err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, item := range result {
		size := len(item.Text) + item.OverheadBytes
		used += size
		if size > 100 || !utf8.ValidString(item.Text) {
			t.Fatal("item exceeded serialized budget or split UTF-8")
		}
	}
	if used > 160 || !result[0].Truncated || !result[1].Truncated {
		t.Fatalf("serialized budget ignored: %+v", result)
	}
	for _, items := range [][]ContextItem{{{OverheadBytes: -1}}, {{OverheadBytes: 101}}, {{OverheadBytes: 90}, {OverheadBytes: 90}}} {
		if _, err := AssembleContext(items, 160, 100); err == nil {
			t.Fatal("accepted metadata larger than available budget")
		}
	}
}
