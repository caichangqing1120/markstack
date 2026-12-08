package exporthtml

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCJKTypographyCSSTextSpacingTrimMapping(t *testing.T) {
	sample := []byte("「中文排版测试。」\n")

	offHTML, err := RenderMarkdownWithOptions(sample, nil, Options{PunctCompression: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(offHTML, []byte("text-spacing-trim:space-all")) {
		t.Fatalf("off mode must map to text-spacing-trim:space-all, got:\n%s", offHTML)
	}

	edgesHTML, err := RenderMarkdownWithOptions(sample, nil, Options{PunctCompression: "edges"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(edgesHTML, []byte("text-spacing-trim:trim-start")) {
		t.Fatalf("edges mode must map to text-spacing-trim:trim-start, got:\n%s", edgesHTML)
	}
	if bytes.Contains(edgesHTML, []byte("proportional-width")) {
		t.Fatalf("edges mode must not emit font-variant-east-asian:proportional-width:\n%s", edgesHTML)
	}

	for _, mode := range []string{"", "all"} {
		allHTML, err := RenderMarkdownWithOptions(sample, nil, Options{PunctCompression: mode})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(allHTML, []byte("text-spacing-trim:normal;hanging-punctuation:allow-end")) {
			t.Fatalf("mode %q must map to text-spacing-trim:normal, got:\n%s", mode, allHTML)
		}
		if bytes.Contains(allHTML, []byte("text-spacing-trim:space-all")) {
			t.Fatalf("mode %q must not emit space-all", mode)
		}
	}
}

func extractMainInnerHTML(t *testing.T, doc string) string {
	t.Helper()
	start := strings.Index(doc, "<main>")
	end := strings.Index(doc, "</main>")
	if start < 0 || end <= start {
		t.Fatalf("missing <main>...</main> in:\n%s", doc)
	}
	return doc[start+len("<main>") : end]
}

func TestSafeHTMLParityAndXSSRejection(t *testing.T) {
	md := []byte("# 安全 HTML 导出\n\n" +
		"快捷键 <kbd>Cmd</kbd>+<kbd>S</kbd>，彩色 <span style=\"color:red;background-color:#ff0\">警示</span> 与 <font color=\"blue\">蓝字</font>。\n\n" +
		"<details open>\n<summary>展开 **说明**</summary>\n\n折叠内 **加粗** 与 <kbd>Enter</kbd>。\n\n</details>\n\n" +
		"<details><summary>单块详情</summary><p>单块正文</p></details>\n")

	out, err := RenderMarkdown(md, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	mainHTML := extractMainInnerHTML(t, s)
	for _, want := range []string{
		"<kbd>Cmd</kbd>",
		"<kbd>S</kbd>",
		`<span style="color:#dc2626;background-color:#ffff00">警示</span>`,
		`<span style="color:#2563eb">蓝字</span>`,
		`<details open=""><summary>展开 <strong>说明</strong></summary>`,
		`<p>折叠内 <strong>加粗</strong> 与 <kbd>Enter</kbd>。</p>`,
		`<details><summary>单块详情</summary><p>单块正文</p>`,
	} {
		if !strings.Contains(mainHTML, want) {
			t.Errorf("RenderMarkdown <main> missing %q in:\n%s", want, mainHTML)
		}
	}
	if !strings.Contains(s, `default-src 'none'; img-src data:;`) {
		t.Errorf("RenderMarkdown omitted strict CSP header")
	}
	if strings.Contains(s, "原始 HTML（未执行）") {
		t.Errorf("safe HTML tags were unexpectedly dumped to unsupported appendix:\n%s", s)
	}
	assertInertDOM(t, out)

	// Unsafe / XSS inputs must remain strictly inert (never inside active <main> DOM).
	xssMD := []byte(
		`<span style="background-color:url(javascript:alert(1))">bad1</span>` + "\n\n" +
			`<span style="color:expression(alert(2))">bad2</span>` + "\n\n" +
			`<span style="color:\72 ed">bad3</span>` + "\n\n" +
			`<span style="color:red" onclick="alert(3)">bad4</span>` + "\n\n" +
			`<details onclick="alert(4)"><summary>x</summary>body</details>` + "\n\n" +
			`<details><summary onclick="alert(5)">x</summary>body</details>` + "\n\n" +
			`<details><summary>safe</summary><script>alert(6)</script></details>` + "\n\n" +
			"<details>\n<summary>multi</summary>\n\n<script>alert(7)</script>\n\n</details>\n",
	)
	xssOut, err := RenderMarkdown(xssMD, nil)
	if err != nil {
		t.Fatal(err)
	}
	xs := string(xssOut)
	xssMain := extractMainInnerHTML(t, xs)
	for _, forbidden := range []string{`url(`, `expression(`, `onclick=`, `<script`, `javascript:`} {
		if strings.Contains(strings.ToLower(xssMain), forbidden) {
			t.Errorf("XSS payload %q leaked into active <main> HTML:\n%s", forbidden, xssMain)
		}
	}
	if !strings.Contains(xs, "原始 HTML（未执行）") {
		t.Fatalf("expected unsafe markup recorded in inert appendix")
	}
	assertInertDOM(t, xssOut)

	// Rich HTML sanitizer preserves safe color/background-color & kbd/details/summary while stripping XSS.
	rich := []byte(
		`<p><kbd onclick="bad()">Esc</kbd> ` +
			`<span style="color: rgb(16, 185, 129); background-color: white; position: fixed">ok</span> ` +
			`<span style="color: red; background-color: url(https://evil.test/x)">nope</span> ` +
			`<span style="color: expression(alert(1))">expr</span></p>` +
			`<details open onclick="bad()"><summary onmouseover="bad()">Head</summary><p>Body</p></details>`,
	)
	richOut, err := RenderRichHTML(rich, nil)
	if err != nil {
		t.Fatal(err)
	}
	richMain := extractMainInnerHTML(t, string(richOut))
	for _, want := range []string{
		`<kbd>Esc</kbd>`,
		`<span style="color:#10b981;background-color:#ffffff">ok</span>`,
		`<details open=""><summary>Head</summary><p>Body</p></details>`,
	} {
		if !strings.Contains(richMain, want) {
			t.Errorf("RenderRichHTML <main> missing %q in:\n%s", want, richMain)
		}
	}
	for _, forbidden := range []string{"position:", `onclick=`, `onmouseover=`, `url(`, `expression(`} {
		if strings.Contains(strings.ToLower(richMain), forbidden) {
			t.Errorf("RenderRichHTML leaked unsafe content %q into <main>:\n%s", forbidden, richMain)
		}
	}
	assertInertDOM(t, richOut)
}

func TestZhihuMathSkipsInlineCodeCurrencyFencesAndLineNumbers(t *testing.T) {
	md := []byte(
		"环境变量 `$HOME` and `$PATH`，多反引号 ``$a + b$`` 与 `$$display$$`。\n\n" +
			"价格是 $5 and $10，区间 $5-$10，中文价格$5，公式$x^2$，转义 \\$E=mc^2\\$。\n\n" +
			"真实公式 $E = mc^2$ 与 $1+2=3$。\n\n" +
			"```bash\necho $HOME $PATH\n~~~\necho $USER $SHELL\n```\n\n" +
			"~~~sh\necho $ALPHA $BETA\n```\necho $GAMMA $DELTA\n~~~\n\n" +
			"$$\n\\int_0^1 x\\,dx\n$$\n",
	)
	res, err := RenderPublishHTML(md, PublishOptions{
		Preset:          PublishZhihu,
		CodeLineNumbers: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, literal := range []string{"$HOME", "$PATH", "$a + b$", "$$display$$", "$5 and $10", "$5-$10", "$USER", "$SHELL", "$ALPHA", "$BETA", "$GAMMA", "$DELTA"} {
		if !strings.Contains(res.HTML, literal) {
			t.Errorf("Zhihu export wrongly altered literal %q:\n%s", literal, res.HTML)
		}
	}
	if got := strings.Count(res.HTML, `eeimg="1"`); got != 4 {
		t.Fatalf("expected exactly 4 Zhihu equations ($x^2$, $E = mc^2$, $1+2=3$, display integral), got %d:\n%s", got, res.HTML)
	}
	// CodeLineNumbers must NOT prepend unstyled "1\n2\n3" gutter spans for Zhihu.
	if strings.Contains(res.HTML, "<pre><span> 1\n") {
		t.Fatalf("Zhihu code block unexpectedly included line-number gutter:\n%s", res.HTML)
	}
}

func TestWeChatImageScanIgnoresCodeBlocksAndExpandsWikiEmbeds(t *testing.T) {
	md := []byte(
		"行内示例 `![inline](fake/inline.png)` 与 `![[fake/wiki-inline.png]]`。\n\n" +
			"```markdown\n![fenced](fake/fenced.png)\n~~~\n![still-fenced](fake/still.png)\n```\n\n" +
			"~~~md\n![tilde](fake/tilde.png)\n```\n![still-tilde](fake/tilde2.png)\n~~~\n\n" +
			"真实图片 ![real](assets/real.png) 和双链图片 ![[assets/wiki.png|维基图]]。\n",
	)
	res, err := RenderPublishHTML(md, PublishOptions{
		Preset:    PublishWeChat,
		LoadImage: func(string) ([]byte, error) { return nil, os.ErrNotExist },
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"assets/real.png", "assets/wiki.png"}
	if len(res.LocalImagesPending) != len(want) || res.LocalImagesPending[0] != want[0] || res.LocalImagesPending[1] != want[1] {
		t.Fatalf("LocalImagesPending = %v, want %v", res.LocalImagesPending, want)
	}
}

func TestWeChatVectorPolicyConsistentBetweenClipboardAndPublish(t *testing.T) {
	md := []byte("公式 $a^2 + b^2 = c^2$\n\n```mermaid\nflowchart LR\n  A --> B\n```\n")
	clipHTML, _, err := RenderClipboardHTMLWithTheme(md, ClipboardThemeWechatBlue, nil)
	if err != nil {
		t.Fatal(err)
	}
	pubRes, err := RenderPublishHTML(md, PublishOptions{Preset: PublishWeChat})
	if err != nil {
		t.Fatal(err)
	}
	for name, htmlOut := range map[string]string{"clipboard": clipHTML, "publish": pubRes.HTML} {
		if strings.Count(htmlOut, "<svg") < 2 {
			t.Errorf("%s wechat output missing inline <svg> vectors:\n%s", name, htmlOut)
		}
		if strings.Contains(htmlOut, "data:image/png;base64,") {
			t.Errorf("%s wechat output unexpectedly rasterized vectors to data:image/png:\n%s", name, htmlOut)
		}
	}
}

func TestTableColumnAlignmentPreserved(t *testing.T) {
	md := []byte("| 左 | 中 | 右 |\n| :--- | :---: | ---: |\n| a | b | c |\n")
	out, err := RenderMarkdown(md, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{`style="text-align:left"`, `style="text-align:center"`, `style="text-align:right"`} {
		if strings.Count(s, want) != 2 {
			t.Errorf("expected 2 occurrences of %q (th+td), got %d in:\n%s", want, strings.Count(s, want), s)
		}
	}
}

func TestDetailsSummaryCaseFoldingUnicodeAndInlineCodeP(t *testing.T) {
	// U+023A (Ⱥ, 2B -> 3B under strings.ToLower), U+023E (Ⱦ, 2B -> 3B),
	// and U+0130 (İ, 2B -> 1B) must neither panic nor corrupt UTF-8.
	md := []byte(
		"<details><summary>Ⱥ</summary></details>\n\n" +
			"<details><summary>Ⱦ</summary>ok</details>\n\n" +
			"<details><summary>İ</summary>body</details>\n\n" +
			"<details><SUMMARY>Mixed İȺ</SUMMARY><p>literal `<p>` tag</p></details>\n",
	)
	out, err := RenderMarkdown(md, nil)
	if err != nil {
		t.Fatal(err)
	}
	mainHTML := extractMainInnerHTML(t, string(out))
	for _, want := range []string{
		"<details><summary>Ⱥ</summary></details>",
		"<details><summary>Ⱦ</summary><p>ok</p>",
		"<details><summary>İ</summary><p>body</p>",
		"<details><summary>Mixed İȺ</summary><p>literal <code>&lt;p&gt;</code> tag</p>",
	} {
		if !strings.Contains(mainHTML, want) {
			t.Errorf("missing %q in:\n%s", want, mainHTML)
		}
	}
	assertInertDOM(t, out)
}

func TestUnclosedDetailsLinearTimeSingleBlockMathAnd5KImage(t *testing.T) {
	// 1. 3,000 unclosed <details> blocks must process in O(N) single-pass stack time.
	const count = 3000
	unclosed := []byte(strings.Repeat("<details>\n\n", count))
	start := time.Now()
	if _, err := RenderMarkdown(unclosed, nil); err != nil {
		t.Fatalf("RenderMarkdown on %d unclosed <details>: %v", count, err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("promoteSafeDetailsBlocks took %v on %d unclosed blocks (quadratic regression?)", elapsed, count)
	}

	// 2. Single-block <details> renders inline math as vector SVG (matching multi-block <details>)
	// while legacy MarkdownFragment never panics.
	mathDetails := []byte("<details><summary>定理 $E=mc^2$</summary><p>证明 $a+b$</p></details>\n")
	if frag, err := MarkdownFragment(mathDetails); err != nil || !bytes.Contains(frag, []byte("<details><summary>")) {
		t.Fatalf("MarkdownFragment single-block math details failed: err=%v frag=%s", err, frag)
	}
	htmlOut, err := RenderMarkdown(mathDetails, nil)
	if err != nil {
		t.Fatal(err)
	}
	mainHTML := extractMainInnerHTML(t, string(htmlOut))
	if strings.Count(mainHTML, "<svg") < 2 {
		t.Fatalf("expected >= 2 vector math <svg> elements inside single-block <details>, got:\n%s", mainHTML)
	}

	// 3. 5120x10 5K Retina PNG renders as data:image/png;base64 while 9000x10 oversized PNG falls back.
	var wide5K, tooWide bytes.Buffer
	if err := png.Encode(&wide5K, image.NewRGBA(image.Rect(0, 0, 5120, 10))); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&tooWide, image.NewRGBA(image.Rect(0, 0, 9000, 10))); err != nil {
		t.Fatal(err)
	}
	imgOut, err := RenderMarkdown([]byte("![5k](assets/5k.png)\n\n![big](assets/big.png)\n"), func(p string) ([]byte, error) {
		switch p {
		case "assets/5k.png":
			return wide5K.Bytes(), nil
		case "assets/big.png":
			return tooWide.Bytes(), nil
		default:
			return nil, os.ErrNotExist
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	imgStr := string(imgOut)
	if !strings.Contains(imgStr, "data:image/png;base64,") || strings.Contains(imgStr, "[图片不可用: 5k]") || !strings.Contains(imgStr, "[图片不可用: big]") {
		t.Fatalf("unexpected 8192px image export output:\n%s", imgStr)
	}
}
