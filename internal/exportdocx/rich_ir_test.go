package exportdocx

import (
	"bytes"
	"errors"
	"testing"

	"markstack/internal/exporthtml"
)

func TestRenderRichHTMLIRMatchesLegacy(t *testing.T) {
	sources := []string{
		"\ufeff<p>正文 <strong>加粗</strong></p><img src=\"a.png\" alt=\"a\">",
		"<div class=\"x\"><h2>标题</h2><ul><li>一</li><li>二</li></ul></div>",
		"<table><tr><td>a</td><td>b</td></tr></table><pre><code>x := 1</code></pre>",
	}
	load := func(string) ([]byte, error) { return nil, errors.New("missing") }
	for _, source := range sources {
		want, err := RenderRichHTMLWithOptions([]byte(source), load, Options{})
		if err != nil {
			t.Fatalf("legacy render(%q): %v", source, err)
		}
		doc, err := exporthtml.CompileRichHTMLFragmentIR([]byte(source))
		if err != nil {
			t.Fatalf("compile IR(%q): %v", source, err)
		}
		got, err := RenderIR(doc, load, Options{})
		if err != nil {
			t.Fatalf("render IR(%q): %v", source, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("rich HTML fragment IR output differs from legacy for %q", source)
		}
	}
	if _, err := exporthtml.CompileRichHTMLFragmentIR([]byte{0xff, 0xfe}); err == nil {
		t.Fatal("invalid UTF-8 rich HTML compiled without error")
	}
	if _, err := exporthtml.CompileRichHTMLFragmentIR(bytes.Repeat([]byte("a"), 16<<20+1)); !errors.Is(err, exporthtml.ErrTooLarge) {
		t.Fatalf("oversized rich HTML err = %v, want ErrTooLarge", err)
	}
}
