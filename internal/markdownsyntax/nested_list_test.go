package markdownsyntax

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
)

func TestListEnterRetainsNestedHTML(t *testing.T) {
	md := goldmark.New(goldmark.WithExtensions(Markdown{}))
	src := "- root\n  - middle\n    - leaf\n    - \n\n   2. next\n9. end\n"
	var out bytes.Buffer
	if err := md.Convert([]byte(src), &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Count(s, "<ol ") != 2 || !strings.Contains(s, "<ol start=\"2\">") || !strings.Contains(s, "<ol start=\"9\">") ||
		!strings.Contains(s, "<li></li>") || strings.Index(s, "<ol start=\"2\">") > strings.LastIndex(s, "</ul>") || strings.Index(s, "<ol start=\"9\">") < strings.LastIndex(s, "</ul>") {
		t.Fatalf("wrong exported hierarchy: %s", s)
	}
}

func TestListEnterPreservesNonListBoundaries(t *testing.T) {
	plain := goldmark.New()
	extended := goldmark.New(goldmark.WithExtensions(Markdown{}))
	for _, tail := range []string{
		"9. outside", "- outside", "  text", "  > quote", "  2.almost", "  1234567890. too long",
		"  ---", "  - - -", "  * * *", "  ### Title", "  ~~~go\n  1. code\n  ~~~", "        - literal",
	} {
		src := []byte("- parent\n  - child\n  - \n\n" + tail + "\n")
		var want, got bytes.Buffer
		if err := plain.Convert(src, &want); err != nil {
			t.Fatal(err)
		}
		if err := extended.Convert(src, &got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want.Bytes(), got.Bytes()) {
			t.Errorf("%q changed outside list: %q vs %q", tail, got.String(), want.String())
		}
	}
}
