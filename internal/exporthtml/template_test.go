package exporthtml

import (
	"strings"
	"testing"
)

func TestCustomOfflinePageTemplate(t *testing.T) {
	opts := Options{Template: PageTemplate{
		Layout: `<!doctype html><html><head><style>.report{padding:2em}</style><script>alert(1)</script></head><body><article class="report" onclick="oops()"><header>{{title}}</header>{{content}}<footer>Team</footer></article></body></html>`,
		CSS:    "h1 {color:#008844}", Before: `<p>公司</p>`, After: `<div>完毕</div><img src="https://example.invalid/track"><script>ignored()</script>`,
	}}
	for _, source := range []string{"# A & B\n\n项目正文", "<h1>A &amp; B</h1><p>项目正文</p>"} {
		fn := RenderMarkdownWithOptions
		if strings.HasPrefix(source, "<") {
			fn = RenderRichHTMLWithOptions
		}
		output, err := fn([]byte(source), nil, opts)
		if err != nil {
			t.Fatal(err)
		}
		doc := string(output)
		for _, want := range []string{`<article class="report">`, "<header>A &amp; B</header>", ".report{padding:2em}", "h1 {color:#008844}", "公司", "完毕", "default-src 'none'"} {
			if !strings.Contains(doc, want) {
				t.Errorf("missing %q", want)
			}
		}
		if strings.Count(doc, "项目正文") != 1 || strings.Index(doc, "公司") > strings.Index(doc, "项目正文") || strings.Index(doc, "完毕") < strings.Index(doc, "项目正文") {
			t.Fatal("misplaced template content")
		}
		for _, bad := range []string{"<script", "onclick=", "example.invalid", "ignored()", "{{content}}"} {
			if strings.Contains(doc, bad) {
				t.Errorf("unsafe content %s", bad)
			}
		}
	}
}

func TestRejectEscapedCSSResource(t *testing.T) {
	for _, css := range []string{`p { background: \75rl(https://example.org/); }`, `@\69mport 'https://example.org/';`} {
		if err := ValidateCSS(css); err == nil {
			t.Errorf("accepted %q", css)
		}
	}
}

func TestRejectInvalidPageTemplate(t *testing.T) {
	for _, tpl := range []PageTemplate{{Layout: "<p>missing</p>"}, {Layout: "{{content}}{{content}}"}, {Layout: `<div id="{{content}}">x</div>`}, {CSS: "</style><script>x</script>"}, {CSS: "@import 'https://example.org';"}} {
		if data, err := RenderMarkdownWithOptions([]byte("hi"), nil, Options{Template: tpl}); err == nil || len(data) > 0 {
			t.Fatal("unusable template was silently accepted")
		}
	}
}
