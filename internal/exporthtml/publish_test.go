package exporthtml

import (
	"bytes"
	"fmt"
	"os"
	"slices"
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

func TestPublishWeChatResolvesRenderedImageNodes(t *testing.T) {
	const source = "\xef\xbb\xbf" +
		"![Reference][photo] ![Repeat][photo] ![Spaced](<assets/space name.png>) ![Encoded](assets/space%20name.png)\r\n\r\n" +
		"[photo]: assets/reference.png \"Caption\"\r\n\r\n" +
		"<img src=\"assets/raw image.png\" alt=\"Raw block\">\r\n\r\n" +
		"Text <img src='assets/raw-inline.png' alt='Raw inline'>.\r\n\r\n" +
		"![Remote](https://example.com/remote.png) ![Missing](assets/missing.png) ![Failed](assets/failed.png) ![Bad URL](assets/bad-url.png)\r\n\r\n" +
		"\\![Escaped](assets/escaped.png) `![Inline example](assets/inline-example.png)`\r\n\r\n" +
		"    ![Indented example](assets/indented-example.png)\r\n\r\n" +
		"```md\r\n<img src='assets/fenced-example.png'>\r\n```\r\n"
	md := []byte(source)
	withoutUpload, err := RenderPublishHTML(md, PublishOptions{Preset: PublishWeChat})
	if err != nil {
		t.Fatal(err)
	}
	wantPending := []string{"assets/reference.png", "assets/space name.png", "assets/raw image.png", "assets/raw-inline.png", "assets/missing.png", "assets/failed.png", "assets/bad-url.png"}
	if !slices.Equal(withoutUpload.LocalImagesPending, wantPending) {
		t.Errorf("pending without uploader = %v, want %v", withoutUpload.LocalImagesPending, wantPending)
	}
	var uploads []string
	withUpload, err := RenderPublishHTML(md, PublishOptions{
		Preset: PublishWeChat,
		LoadImage: func(path string) ([]byte, error) {
			if path == "assets/missing.png" || strings.Contains(path, "%20") {
				return nil, os.ErrNotExist
			}
			return []byte("fixture"), nil
		},
		UploadImage: func(path string, _ []byte) (string, error) {
			uploads = append(uploads, path)
			switch path {
			case "assets/failed.png":
				return "", fmt.Errorf("fixture upload failed")
			case "assets/bad-url.png":
				return "https:///missing-host.png", nil
			}
			return "https://cdn.example.com/" + strings.ReplaceAll(path, " ", "%20"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantUploads := []string{"assets/reference.png", "assets/space name.png", "assets/raw image.png", "assets/raw-inline.png", "assets/failed.png", "assets/bad-url.png"}
	if !slices.Equal(uploads, wantUploads) || withUpload.UploadedCount != 4 {
		t.Errorf("uploads = %v, uploaded count = %d, want %v and 4 successes", uploads, withUpload.UploadedCount, wantUploads)
	}
	wantPending = []string{"assets/missing.png", "assets/failed.png", "assets/bad-url.png"}
	if !slices.Equal(withUpload.LocalImagesPending, wantPending) {
		t.Errorf("pending after upload = %v, want %v", withUpload.LocalImagesPending, wantPending)
	}
	for _, attr := range []string{`src="https://cdn.example.com/assets/reference.png"`, `src="https://cdn.example.com/assets/space%20name.png"`, `src="https://cdn.example.com/assets/raw%20image.png"`, `src="https://cdn.example.com/assets/raw-inline.png"`, `src="https://example.com/remote.png"`, `alt="Repeat"`} {
		if !strings.Contains(withUpload.HTML, attr) {
			t.Errorf("missing %s in published HTML", attr)
		}
	}
	for _, example := range []string{"!Escaped", "assets/inline-example.png", "assets/indented-example.png", "assets/fenced-example.png"} {
		if !strings.Contains(withUpload.PlainText, example) {
			t.Errorf("clipboard text lost literal image example %s", example)
		}
	}
	if string(md) != source {
		t.Fatal("publishing changed source bytes")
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

func TestPublishLiteralPercentNamePrecedesDecodedFilename(t *testing.T) {
	var uploaded string
	result, err := RenderPublishHTML([]byte(`![photo](assets/a%20b.gif)`), PublishOptions{
		Preset:    PublishWeChat,
		LoadImage: func(name string) ([]byte, error) { return []byte(name), nil },
		UploadImage: func(name string, data []byte) (string, error) {
			uploaded = name
			if string(data) != "assets/a%20b.gif" {
				t.Errorf("wrong local filename read: %q", data)
			}
			return "https://cdn.example/picture.gif", nil
		},
	})
	if err != nil || result.UploadedCount != 1 || uploaded != "assets/a%20b.gif" {
		t.Fatalf("percent filename lost: uploaded=%q result=%+v err=%v", uploaded, result, err)
	}
}
