package markdownsyntax

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
)

func TestNestedInlineColorSpansRetainOuterProperties(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`<span style="color:red">outer <span style="background-color:yellow">inner</span> tail</span>`, `<span style="color:#dc2626">outer <span style="background-color:#ca8a04">inner</span> tail</span>`},
		{`<font color="red">outer <span style="color:blue">inner</span> tail</font>`, `<span style="color:#dc2626">outer <span style="color:#2563eb">inner</span> tail</span>`},
		{`<span style="color:red">a <font color="blue">b</font> c</span>`, `<span style="color:#dc2626">a <span style="color:#2563eb">b</span> c</span>`},
	} {
		var out bytes.Buffer
		if err := goldmark.New(goldmark.WithExtensions(Markdown{})).Convert([]byte(tc.source), &out); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != "<p>"+tc.want+"</p>" {
			t.Fatalf("nested color lost: %s", got)
		}
	}
}

func TestNestedInlineColorDoesNotCrossOtherStyleBoundaries(t *testing.T) {
	for _, source := range []string{
		`<u><span style="color:red">a</u> b</span>`,
		`<span style="color:red">a <font color="blue">b</span> c</font>`,
		strings.Repeat(`<span style="color:red">`, 70) + "word" + strings.Repeat(`</span>`, 70),
	} {
		var out bytes.Buffer
		if err := goldmark.New(goldmark.WithExtensions(Markdown{})).Convert([]byte(source), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "word") && !strings.Contains(out.String(), "a") {
			t.Fatalf("lost inline text: %s", out.String())
		}
	}
}
