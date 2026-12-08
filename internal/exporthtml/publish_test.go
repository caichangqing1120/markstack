package exporthtml

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
)

func TestPublishWeChatZeroClassZeroStyleAndImageUpload(t *testing.T) {
	md := []byte("# 在Go1.26中写文章\n\n正文引用 [官网](https://example.com)、公式 $E=mc^2$ 与本地图片 ![图](assets/pic.png)。\n\n```mermaid\nflowchart LR\n    A --> B\n```\n\n```go\nfunc Hello() {}\n```\n\n脚注测试[^1]。\n\n[^1]: 参考说明。\n")
	fakePNG := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

	// 1. Without uploader: reports pending local image, zero class/style tags.
	res, err := RenderPublishHTML(md, PublishOptions{
		Preset:           PublishWeChat,
		CJKVisualSpacing: true,
		CodeLineNumbers:  true,
		LoadImage:        func(string) ([]byte, error) { return nil, os.ErrNotExist },
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.HTML, " class=") || strings.Contains(strings.ToLower(res.HTML), "<style") {
		t.Fatalf("WeChat HTML must contain zero class attributes or <style> tags:\n%s", res.HTML)
	}
	if !strings.Contains(res.HTML, "<svg") || strings.Contains(res.HTML, "data:image/png") {
		t.Fatalf("WeChat HTML should preserve inline <svg> for math/Mermaid without data:image/png URIs:\n%s", res.HTML)
	}
	if !strings.Contains(res.HTML, "width:0.12em") {
		t.Fatalf("expected 0.12em CJK-Latin visual micro-spacing in WeChat HTML")
	}
	if len(res.LocalImagesPending) != 1 || res.LocalImagesPending[0] != "assets/pic.png" {
		t.Fatalf("LocalImagesPending = %v, want [assets/pic.png]", res.LocalImagesPending)
	}
	if !strings.Contains(res.HTML, "参考") {
		t.Fatalf("expected end-of-article 参考 section for footnotes")
	}

	// 2. With uploader: auto-uploads local image and replaces link with remote HTTPS URL.
	resUp, err := RenderPublishHTML(md, PublishOptions{
		Preset:    PublishWeChat,
		LoadImage: func(string) ([]byte, error) { return fakePNG, nil },
		UploadImage: func(rel string, data []byte) (string, error) {
			return "https://cdn.example.com/" + rel, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resUp.UploadedCount != 1 || len(resUp.LocalImagesPending) != 0 {
		t.Fatalf("uploaded=%d pending=%v", resUp.UploadedCount, resUp.LocalImagesPending)
	}
	if !strings.Contains(resUp.HTML, "https://cdn.example.com/assets/pic.png") {
		t.Fatalf("expected uploaded remote URL in HTML")
	}
}

func TestPublishZhihuAllowlistAndLatexPreservation(t *testing.T) {
	md := []byte("# 主标题\n\n行内公式 $E = mc^2$ 与 <mark>高亮</mark>。\n\n$$\n\\sum_{i=1}^{n} i\n$$\n\n#### 四级标题\n")
	res, err := RenderPublishHTML(md, PublishOptions{
		Preset:           PublishZhihu,
		CJKVisualSpacing: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.HTML, "data-formula=") || !strings.Contains(res.HTML, "zhihu.com/equation?tex=") {
		t.Fatalf("expected preserved Zhihu LaTeX formula attributes:\n%s", res.HTML)
	}
	doc, err := htmlnode.Parse(bytes.NewBufferString(res.HTML))
	if err != nil {
		t.Fatal(err)
	}
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n.Type == htmlnode.ElementNode && n.Data != "html" && n.Data != "head" && n.Data != "body" {
			if !zhihuAllowedTags[n.DataAtom] {
				t.Fatalf("disallowed tag <%s> leaked into Zhihu output", n.Data)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
}

func TestPublishZhihuNeverInjectsFormulaImgInsideAttributes(t *testing.T) {
	md := []byte(`See [Equation](https://example.com/path/$x$/view "Title $z=1$") and ![Plot of $y=x$](https://example.com/plot.png) plus inline $E=mc^2$.` + "\n")
	res, err := RenderPublishHTML(md, PublishOptions{
		Preset:           PublishZhihu,
		CJKVisualSpacing: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.HTML, "MARKSTACKZHIHUMATH") {
		t.Fatalf("unexpanded math placeholder leaked into HTML:\n%s", res.HTML)
	}
	doc, err := htmlnode.Parse(strings.NewReader(res.HTML))
	if err != nil {
		t.Fatal(err)
	}
	foundLink := false
	foundPlotImg := false
	foundFormulaImg := false
	var walk func(*htmlnode.Node)
	walk = func(n *htmlnode.Node) {
		if n.Type == htmlnode.ElementNode {
			for _, a := range n.Attr {
				if strings.Contains(a.Val, "<img") || strings.Contains(a.Val, "eeimg") {
					t.Fatalf("formula <img> broke into <%s %s=%q>:\n%s", n.Data, a.Key, a.Val, res.HTML)
				}
			}
			if n.Data == "a" {
				for _, a := range n.Attr {
					if a.Key == "href" && a.Val == "https://example.com/path/$x$/view" {
						foundLink = true
					}
				}
			}
			if n.Data == "img" {
				src, alt, formula := "", "", ""
				for _, a := range n.Attr {
					switch a.Key {
					case "src":
						src = a.Val
					case "alt":
						alt = a.Val
					case "data-formula":
						formula = a.Val
					}
				}
				if src == "https://example.com/plot.png" && alt == "Plot of $y=x$" {
					foundPlotImg = true
				}
				if formula == "E=mc^2" && strings.HasPrefix(src, "https://www.zhihu.com/equation?tex=") {
					foundFormulaImg = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if !foundLink || !foundPlotImg || !foundFormulaImg {
		t.Fatalf("missing expected nodes (link=%v plotImg=%v formulaImg=%v) in:\n%s", foundLink, foundPlotImg, foundFormulaImg, res.HTML)
	}
}

func TestPublish30SampleStructuralConsistency(t *testing.T) {
	for i := range 30 {
		md := []byte(fmt.Sprintf("# 样本文章 Sample %02d\n\n在Go1.26中编写第%d篇中文技术文章，附 `code`、**加粗** 与链接 [a](https://example.com/%d)。\n\n> 引用一段话。\n\n- 列表一\n- 列表二\n", i+1, i+1, i+1))
		for _, preset := range []PublishPreset{PublishWeChat, PublishZhihu, PublishGeneric} {
			res, err := RenderPublishHTML(md, PublishOptions{Preset: preset, CJKVisualSpacing: true})
			if err != nil || res.HTML == "" {
				t.Fatalf("sample %d preset %s failed: err=%v", i, preset, err)
			}
			if preset == PublishWeChat && (strings.Contains(res.HTML, " class=") || strings.Contains(strings.ToLower(res.HTML), "<style")) {
				t.Fatalf("sample %d wechat leaked class/style", i)
			}
			if !strings.Contains(res.HTML, "width:0.12em") {
				t.Fatalf("sample %d preset %s missing 0.12em CJK gap", i, preset)
			}
		}
	}
}
