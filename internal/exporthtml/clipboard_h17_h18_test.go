package exporthtml

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func h17H18SampleMarkdown() []byte {
	return []byte("# 排版与代码测试\n\n" +
		"行内代码 `inline_var_name` 不应被强加 pre 规则，图片 ![架构示意图](arch.png) 默认不自动生成图注。\n\n" +
		"```go\n" +
		"func formatLongLine(ctx string) string {\n" +
		"\t// 保留制表符缩进与超长代码行，避免公众号移动端强制折行打断对齐\n" +
		"\treturn fmt.Sprintf(\"%s: %s\", ctx, \"very_long_identifier_for_horizontal_scrolling_verification_0123456789\")\n" +
		"}\n" +
		"```\n\n" +
		"| 维度 | Windows | Linux | macOS | 备注说明 |\n" +
		"| --- | --- | --- | --- | --- |\n" +
		"| 渲染引擎 | 原生 Viva | 原生 Viva | 原生 Viva | 无 WebView 依赖 |\n" +
		"| 原文契约 | CRLF 保留 | LF 保留 | LF 保留 | UTF-8 BOM 无损 |\n\n" +
		"| 窄表 | 值 |\n" +
		"| --- | --- |\n" +
		"| A | 1 |\n\n" +
		"行内公式 $a^2 + b^2 = c^2$。\n")
}

func tinySamplePNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestH17WeChatFourThemesCodeAndWideTableBounded(t *testing.T) {
	source := h17H18SampleMarkdown()
	pngData := tinySamplePNG(t)
	loadImg := func(rel string) ([]byte, error) {
		if rel == "arch.png" {
			return pngData, nil
		}
		return nil, nil
	}

	themes := []ClipboardTheme{
		ClipboardThemeClassic,
		ClipboardThemeWechatBlue,
		ClipboardThemeEditorial,
		ClipboardThemeDarkCode,
	}

	for _, theme := range themes {
		t.Run(string(theme), func(t *testing.T) {
			res, err := RenderPublishHTML(source, PublishOptions{
				Preset:    PublishWeChat,
				Theme:     theme,
				LoadImage: loadImg,
			})
			if err != nil {
				t.Fatalf("RenderPublishHTML(%s): %v", theme, err)
			}
			if strings.Contains(res.HTML, " class=") || strings.Contains(strings.ToLower(res.HTML), "<style") {
				t.Fatalf("WeChat output leaked class or <style>:\n%s", res.HTML)
			}
			// Default image output must NOT auto-generate <figure>/<figcaption>.
			if strings.Contains(res.HTML, "<figcaption") || strings.Contains(res.HTML, "<figure") {
				t.Fatalf("auto-caption must stay disabled by default:\n%s", res.HTML)
			}

			doc, err := htmlnode.Parse(strings.NewReader(res.HTML))
			if err != nil {
				t.Fatalf("parse HTML: %v", err)
			}

			var (
				foundPreCode    bool
				foundInlineCode bool
				wideWrappers    int
				wideTables      int
				narrowTables    int
				foundTabInCode  bool
			)
			var walk func(*htmlnode.Node, bool)
			walk = func(n *htmlnode.Node, inPre bool) {
				if n.Type == htmlnode.ElementNode {
					style := attribute(n, "style")
					switch n.DataAtom {
					case atom.Pre:
						for _, req := range []string{"white-space:pre", "word-wrap:normal", "overflow-x:auto", "-webkit-overflow-scrolling:touch"} {
							if !strings.Contains(style, req) {
								t.Errorf("<pre> missing %q in style=%q", req, style)
							}
						}
					case atom.Code:
						if inPre {
							foundPreCode = true
							for _, req := range []string{"white-space:pre", "word-wrap:normal", "overflow-x:auto", "-webkit-overflow-scrolling:touch"} {
								if !strings.Contains(style, req) {
									t.Errorf("<pre><code> missing %q in style=%q", req, style)
								}
							}
							var raw strings.Builder
							collectNodePlainText(n, &raw)
							if strings.Contains(raw.String(), "\t") {
								foundTabInCode = true
							}
							if !strings.Contains(raw.String(), "保留制表符缩进") || !strings.Contains(raw.String(), "very_long_identifier_for_horizontal_scrolling_verification_0123456789") {
								t.Errorf("<pre><code> lost Chinese or long code content: %q", raw.String())
							}
						} else {
							foundInlineCode = true
							if strings.Contains(style, "white-space:pre") || strings.Contains(style, "overflow-x:auto") {
								t.Errorf("inline <code> must stay separated from <pre><code> whitespace rules, got style=%q", style)
							}
						}
					case atom.Section:
						if strings.Contains(style, "overflow-x:auto") && strings.Contains(style, "-webkit-overflow-scrolling:touch") {
							wideWrappers++
						}
					case atom.Table:
						if isTableScrollWrapper(n.Parent) {
							wideTables++
							if !strings.Contains(style, "min-width:") {
								t.Errorf("wrapped wide <table> must declare scrollable min-width, got style=%q", style)
							}
						} else {
							narrowTables++
						}
					}
				}
				nextPre := inPre || (n.Type == htmlnode.ElementNode && n.DataAtom == atom.Pre)
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, nextPre)
				}
			}
			walk(doc, false)

			if !foundPreCode || !foundInlineCode {
				t.Fatalf("missing code nodes: preCode=%v inlineCode=%v", foundPreCode, foundInlineCode)
			}
			if !foundTabInCode {
				t.Fatal("tab indentation inside <pre><code> was lost")
			}
			if wideWrappers != 1 || wideTables != 1 || narrowTables != 1 {
				t.Fatalf("table wrapping counts: wrappers=%d wide=%d narrow=%d, want 1/1/1\n%s", wideWrappers, wideTables, narrowTables, res.HTML)
			}

			// Plain-text fallback must remain complete.
			for _, needle := range []string{"排版与代码测试", "inline_var_name", "formatLongLine", "Windows", "UTF-8 BOM 无损", "架构示意图"} {
				if !strings.Contains(res.PlainText, needle) {
					t.Errorf("plain fallback missing %q:\n%s", needle, res.PlainText)
				}
			}

			// Idempotency: re-running wrapWideClipboardTables on the parsed DOM must never double-wrap.
			wrapWideClipboardTables(doc)
			wrapWideClipboardTables(doc)
			sectionCount := 0
			var countSections func(*htmlnode.Node)
			countSections = func(n *htmlnode.Node) {
				if n.Type == htmlnode.ElementNode && n.DataAtom == atom.Section && strings.Contains(attribute(n, "style"), "overflow-x:auto") {
					sectionCount++
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					countSections(c)
				}
			}
			countSections(doc)
			if sectionCount != 1 {
				t.Fatalf("wrapWideClipboardTables not idempotent: section count=%d, want 1", sectionCount)
			}
		})
	}
}

func TestH18ZhihuPostSanitizeFinalOutput(t *testing.T) {
	source := h17H18SampleMarkdown()
	pngData := tinySamplePNG(t)
	res, err := RenderPublishHTML(source, PublishOptions{
		Preset: PublishZhihu,
		LoadImage: func(rel string) ([]byte, error) {
			if rel == "arch.png" {
				return pngData, nil
			}
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("RenderPublishHTML(zhihu): %v", err)
	}

	// Zhihu strips <section> and inline code/table styles; final output must NOT rely on them.
	if strings.Contains(res.HTML, "<section") {
		t.Fatalf("Zhihu final output must not contain <section>:\n%s", res.HTML)
	}
	if strings.Contains(res.HTML, "overflow-x:auto") || strings.Contains(res.HTML, "-webkit-overflow-scrolling") {
		t.Fatalf("Zhihu final output must not contain stripped CSS properties:\n%s", res.HTML)
	}
	if strings.Contains(res.HTML, "<figcaption") || strings.Contains(res.HTML, "<figure") {
		t.Fatalf("Zhihu output must not auto-generate captions by default:\n%s", res.HTML)
	}

	doc, err := htmlnode.Parse(strings.NewReader(res.HTML))
	if err != nil {
		t.Fatalf("parse Zhihu HTML: %v", err)
	}
	var (
		preCodeCount    int
		inlineCodeCount int
		tableCount      int
		formulaImgCount int
		photoImgCount   int
		tabPreserved    bool
	)
	var walk func(*htmlnode.Node, bool)
	walk = func(n *htmlnode.Node, inPre bool) {
		if n.Type == htmlnode.ElementNode && n.Data != "html" && n.Data != "head" && n.Data != "body" {
			if !zhihuAllowedTags[n.DataAtom] {
				t.Fatalf("disallowed tag <%s> in Zhihu final output", n.Data)
			}
			for _, a := range n.Attr {
				if a.Key == "class" {
					t.Fatalf("class attribute leaked onto <%s> in Zhihu output", n.Data)
				}
				if a.Key == "style" && !(n.DataAtom == atom.Span && strings.Contains(a.Val, "0.12em")) {
					t.Fatalf("unexpected style=%q on <%s> in Zhihu output", a.Val, n.Data)
				}
			}
			switch n.DataAtom {
			case atom.Code:
				if inPre {
					preCodeCount++
					var raw strings.Builder
					collectNodePlainText(n, &raw)
					if strings.Contains(raw.String(), "\t") {
						tabPreserved = true
					}
					if !strings.Contains(raw.String(), "very_long_identifier_for_horizontal_scrolling_verification_0123456789") {
						t.Errorf("Zhihu <pre><code> lost long line: %q", raw.String())
					}
				} else {
					inlineCodeCount++
				}
			case atom.Table:
				tableCount++
			case atom.Img:
				if attribute(n, "data-formula") != "" {
					formulaImgCount++
				} else if attribute(n, "alt") == "架构示意图" {
					photoImgCount++
				}
			}
		}
		nextPre := inPre || (n.Type == htmlnode.ElementNode && n.DataAtom == atom.Pre)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, nextPre)
		}
	}
	walk(doc, false)

	if preCodeCount != 1 || inlineCodeCount != 1 || !tabPreserved {
		t.Fatalf("Zhihu code mismatch: pre=%d inline=%d tab=%v", preCodeCount, inlineCodeCount, tabPreserved)
	}
	if tableCount != 2 {
		t.Fatalf("Zhihu table count=%d, want 2", tableCount)
	}
	if formulaImgCount != 1 || photoImgCount != 1 {
		t.Fatalf("Zhihu images: formula=%d photo=%d, want 1/1", formulaImgCount, photoImgCount)
	}
}
